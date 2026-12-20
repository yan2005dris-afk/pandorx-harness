// Package junie implements the provider.Provider adapter for the
// JetBrains Junie CLI (`junie`).
package junie

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/provider"
	"github.com/yan2005dris-afk/pandorx/internal/provider/cliexec"
	"github.com/yan2005dris-afk/pandorx/internal/provider/textutil"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/executable"
)

const (
	// ProviderName is the canonical identifier of the Junie provider.
	ProviderName = "junie"

	// defaultModel is used when the request omits a model ID.
	defaultModel = "junie-lite"
)

var _ provider.Provider = (*Provider)(nil)

// Provider implements provider.Provider against the JetBrains Junie CLI.
type Provider struct {
	// BinaryPath pins a specific executable path instead of resolving via PATH.
	BinaryPath string

	// APIKey holds an optional Junie token. It reaches the child as
	// JUNIE_API_KEY, never as an argument. Process inspection can expose argv;
	// the environment is not a secrecy boundary against the same user.
	APIKey string

	// ExtraEnv appends additional KEY=VALUE environment entries for the child process.
	ExtraEnv []string

	// Timeout bounds a single Junie CLI invocation; zero disables timeout.
	Timeout time.Duration
}

// New returns a Provider that resolves `junie` from PATH or standard install locations.
func New() *Provider { return &Provider{} }

// NewWithBinary returns a Provider pinned to a specific `junie` binary path.
func NewWithBinary(path string) *Provider { return &Provider{BinaryPath: path} }

// NewWithConfig returns a Provider configured with an optional Junie token.
func NewWithConfig(apiKey string) *Provider {
	p := &Provider{}
	trimmed := strings.TrimSpace(apiKey)
	if trimmed != "" {
		p.APIKey = trimmed
		p.ExtraEnv = []string{"JUNIE_API_KEY=" + trimmed}
	}
	return p
}

// Name satisfies provider.Provider.
func (p *Provider) Name() string { return ProviderName }

// ReadsWorkspace satisfies provider.WorkspaceReader: Junie runs inside the
// repository workspace and inspects/modifies files directly.
func (p *Provider) ReadsWorkspace() bool { return true }

// ResolveBinary locates the `junie` binary on the machine.
func (p *Provider) ResolveBinary() (string, error) {
	return p.resolveBinary()
}

func (p *Provider) resolveBinary() (string, error) {
	if p.BinaryPath != "" {
		if _, err := os.Stat(p.BinaryPath); err != nil {
			return "", fmt.Errorf("junie: pinned binary %q: %w", p.BinaryPath, err)
		}
		return p.BinaryPath, nil
	}
	if bin, err := cliexec.ResolveBinary("", "junie"); err == nil {
		abs, _ := filepath.Abs(bin)
		return abs, nil
	}
	if home, err := os.UserHomeDir(); err == nil {
		for _, dir := range []string{
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".local", "share", "junie", "current"),
		} {
			for _, candidate := range executable.Candidates(dir, "junie") {
				if _, statErr := os.Stat(candidate); statErr == nil {
					return candidate, nil
				}
			}
		}
	}
	return "", fmt.Errorf("junie: binary not found in PATH or standard installation locations")
}

// Complete runs `junie` non-interactively using --output-format json-stream: each
// step reaches the live writer (the job log) while Junie works, and the final
// result event carries the answer, session and usage. It extracts
// response text, optional session continuity ID, token usage, cost, and lens findings.
func (p *Provider) Complete(ctx context.Context, req provider.ProviderRequest) (provider.ProviderResponse, error) {
	bin, err := p.resolveBinary()
	if err != nil {
		return provider.ProviderResponse{}, err
	}

	model := normalizeModel(req.Model)
	prompt := req.Prompt
	if req.Lens != "" {
		prompt = textutil.WrapLensPrompt(req.Lens, prompt)
	}

	mat, err := materializeCapabilities(req.WorkspaceDir, req.CapabilityRecords)
	if err != nil {
		return provider.ProviderResponse{}, err
	}
	defer func() { _ = mat.Cleanup() }()

	args := []string{
		"--skip-update-check",
		"--output-format", "json-stream",
		"--model", model,
	}
	if ws := strings.TrimSpace(req.WorkspaceDir); ws != "" {
		args = append(args, "--project", ws)
	}
	args = append(args, mat.Args...)
	if sid := strings.TrimSpace(req.SessionID); sid != "" {
		args = append(args, "--session-id", sid, "--resume")
	}
	args = append(args, "--task", prompt)

	env := p.buildEnv()
	var live *streamWriter
	spec := cliexec.Spec{Bin: bin, Args: args, Env: env, Dir: req.WorkspaceDir, Timeout: p.Timeout}
	if req.LiveWriter != nil {
		live = newStreamWriter(req.LiveWriter)
		spec.LiveWriter = live
	}
	res, err := cliexec.Run(ctx, spec)
	if live != nil {
		live.Flush()
	}
	strippedStdout := stripBannerLines(res.Stdout)
	if runErr, ok := err.(*cliexec.RunError); !ok || runErr.Kind == cliexec.KindFailed {
		if failure := startupFailure(strippedStdout, res.Stderr); failure != nil {
			if req.LiveWriter != nil {
				_, _ = fmt.Fprintln(req.LiveWriter, failure)
			}
			return provider.ProviderResponse{}, failure
		}
	}
	if err != nil {
		if runErr, ok := err.(*cliexec.RunError); ok {
			if runErr.Kind == cliexec.KindTimeout {
				return provider.ProviderResponse{}, fmt.Errorf("junie: timeout after %s", p.Timeout)
			}
			if runErr.Kind == cliexec.KindCanceled {
				return provider.ProviderResponse{}, fmt.Errorf("junie: execution canceled: %w", runErr.Err)
			}
			return provider.ProviderResponse{}, fmt.Errorf("junie: %w (stderr=%q, stdout=%q)",
				runErr.Err, strings.TrimSpace(runErr.Stderr), strings.TrimSpace(runErr.Stdout))
		}
		return provider.ProviderResponse{}, err
	}

	if strings.TrimSpace(strippedStdout) == "" && strings.TrimSpace(res.Stderr) != "" {
		return provider.ProviderResponse{}, fmt.Errorf("junie: execution produced no output: %s", strings.TrimSpace(res.Stderr))
	}

	// The activity already reached the live writer while Junie ran. The
	// answer comes from the result event; a single JSON envelope or plain
	// text (older builds) still parses with the previous reader.
	resp, streamErr := parseStream(strippedStdout, req.SessionID)
	if streamErr != nil {
		if strings.Contains(strippedStdout, `"type":"result"`) {
			return provider.ProviderResponse{}, streamErr // a stream that reported a failure
		}
		resp = parseOutput(strippedStdout, req.SessionID)
	}
	resp.DurationMs = res.Duration.Milliseconds()
	resp.Findings, resp.FindingsParseError = parseFindings(req, resp.Output)
	return resp, nil
}

func startupFailure(stdout, stderr string) *provider.ProviderFailure {
	var envelope struct {
		Error  json.RawMessage   `json:"error"`
		Errors []json.RawMessage `json:"errors"`
	}
	if json.Unmarshal([]byte(stdout), &envelope) == nil {
		var messages []string
		for _, raw := range append(envelope.Errors, envelope.Error) {
			var message string
			var details struct {
				Message string `json:"message"`
			}
			if json.Unmarshal(raw, &message) != nil {
				_ = json.Unmarshal(raw, &details)
				message = details.Message
			}
			messages = append(messages, message)
		}
		stdout = strings.Join(messages, "\n")
	}
	for line := range strings.SplitSeq(stderr+"\n"+stdout, "\n") {
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "cannot find authorization. please authenticate before running junie.", "auth token rejected":
			return &provider.ProviderFailure{
				Code:    provider.ProviderAuthFailed,
				Message: "Junie could not authenticate in the execution environment.",
			}
		case "project is not trusted.", "project is not trusted", "the project is not trusted.":
			return &provider.ProviderFailure{
				Code:    provider.ProviderProjectTrustRequired,
				Message: "Junie requires trust for the project in the execution environment.",
			}
		}
	}
	return nil
}

// CountChangedLines satisfies provider.Provider.
func (p *Provider) CountChangedLines(prev, curr string) int {
	return textutil.CountChangedLines(prev, curr)
}

func (p *Provider) buildEnv() []string {
	key := strings.TrimSpace(p.APIKey)
	env := make([]string, 0, len(p.ExtraEnv)+1)
	for _, entry := range p.ExtraEnv {
		if key != "" && strings.HasPrefix(entry, "JUNIE_API_KEY=") {
			continue
		}
		env = append(env, entry)
	}
	if key != "" {
		env = append(env, "JUNIE_API_KEY="+key)
	}
	return env
}

func normalizeModel(model string) string {
	trimmed := strings.TrimSpace(model)
	trimmed = strings.TrimPrefix(trimmed, "junie/")
	trimmed = strings.TrimSpace(trimmed)
	if trimmed == "" {
		return defaultModel
	}
	return trimmed
}

// stripBannerLines removes Junie startup banner lines such as
// `Junie 26.11.1 (4020.10) (pid=123): log file: /.../log.log` from output.
func stripBannerLines(raw string) string {
	lines := strings.Split(raw, "\n")
	i := 0
	for i < len(lines) {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "Junie ") && strings.Contains(trimmed, "log file:") {
			i++
			continue
		}
		break
	}
	return strings.Join(lines[i:], "\n")
}

func parseOutput(stripped, reqSessionID string) provider.ProviderResponse {
	trimmed := strings.TrimSpace(stripped)
	if strings.HasPrefix(trimmed, "{") {
		if resp, ok := tryParseJSONEnvelope(trimmed, reqSessionID); ok {
			return resp
		}
	}

	sessionID := strings.TrimSpace(reqSessionID)
	return provider.ProviderResponse{
		Output:            stripped,
		TokensIn:          0,
		TokensOut:         0,
		CostUSD:           0,
		TokensInMeasured:  ptr(false),
		TokensOutMeasured: ptr(false),
		CostMeasured:      ptr(false),
		SessionID:         sessionID,
		SessionResumed:    sessionID != "",
	}
}

func tryParseJSONEnvelope(trimmed, reqSessionID string) (provider.ProviderResponse, bool) {
	var env struct {
		Result       *string  `json:"result"`
		Output       *string  `json:"output"`
		Response     *string  `json:"response"`
		Message      *string  `json:"message"`
		Text         *string  `json:"text"`
		SessionID    string   `json:"session_id"`
		SessionIDAlt string   `json:"sessionId"`
		TotalCostUSD *float64 `json:"total_cost_usd"`
		CostUSD      *float64 `json:"cost_usd"`
		Usage        *struct {
			InputTokens     *int `json:"input_tokens"`
			InputTokensAlt  *int `json:"inputTokens"`
			OutputTokens    *int `json:"output_tokens"`
			OutputTokensAlt *int `json:"outputTokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal([]byte(trimmed), &env); err != nil {
		return provider.ProviderResponse{}, false
	}

	text, ok := firstNonNilString(env.Result, env.Output, env.Response, env.Message, env.Text)
	if !ok {
		return provider.ProviderResponse{}, false
	}

	sessionID := strings.TrimSpace(env.SessionID)
	if sessionID == "" {
		sessionID = strings.TrimSpace(env.SessionIDAlt)
	}
	if sessionID == "" {
		sessionID = strings.TrimSpace(reqSessionID)
	}

	inTokens, measuredIn := 0, false
	outTokens, measuredOut := 0, false
	if env.Usage != nil {
		if inPtr := firstNonNilInt(env.Usage.InputTokens, env.Usage.InputTokensAlt); inPtr != nil {
			inTokens, measuredIn = *inPtr, true
		}
		if outPtr := firstNonNilInt(env.Usage.OutputTokens, env.Usage.OutputTokensAlt); outPtr != nil {
			outTokens, measuredOut = *outPtr, true
		}
	}

	cost, measuredCost := 0.0, false
	if costPtr := firstNonNilFloat(env.TotalCostUSD, env.CostUSD); costPtr != nil {
		cost, measuredCost = *costPtr, true
	}

	return provider.ProviderResponse{
		Output:            text,
		TokensIn:          inTokens,
		TokensOut:         outTokens,
		CostUSD:           cost,
		TokensInMeasured:  ptr(measuredIn),
		TokensOutMeasured: ptr(measuredOut),
		CostMeasured:      ptr(measuredCost),
		SessionID:         sessionID,
		SessionResumed:    strings.TrimSpace(reqSessionID) != "" && sessionID == strings.TrimSpace(reqSessionID),
	}, true
}

func firstNonNilString(ptrs ...*string) (string, bool) {
	for _, p := range ptrs {
		if p != nil {
			return *p, true
		}
	}
	return "", false
}

func firstNonNilInt(ptrs ...*int) *int {
	for _, p := range ptrs {
		if p != nil {
			return p
		}
	}
	return nil
}

func firstNonNilFloat(ptrs ...*float64) *float64 {
	for _, p := range ptrs {
		if p != nil {
			return p
		}
	}
	return nil
}

func parseFindings(req provider.ProviderRequest, output string) ([]orchestration.Finding, string) {
	if len(req.Lenses) > 0 {
		parsed, err := textutil.ParseFindingsForLenses(req.Lenses, output)
		if err != nil {
			return nil, err.Error()
		}
		return parsed, ""
	}
	if req.Lens != "" {
		parsed, err := textutil.ParseFindings(req.Lens, output)
		if err != nil {
			return nil, err.Error()
		}
		return parsed, ""
	}
	return nil, ""
}

func ptr[V any](v V) *V { return &v }
