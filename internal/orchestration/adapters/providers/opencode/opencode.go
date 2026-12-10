// Package opencode implements the run_flow.Provider adapter for OpenCode,
// supporting both the local `opencode` CLI (`opencode run --format json`)
// and the OpenCode Zen HTTP API (`https://opencode.ai/zen/v1/chat/completions`).
package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/cliexec"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/textutil"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/executable"
)

const (
	// ProviderName is the canonical name of the OpenCode provider.
	ProviderName = "opencode"

	// defaultModel is the free OpenCode Zen model used when none is specified.
	defaultModel = "opencode/big-pickle"

	// defaultAPIBaseURL is the OpenAI-compatible chat completions endpoint of OpenCode Zen.
	defaultAPIBaseURL = "https://opencode.ai/zen/v1/chat/completions"

	// workerAgent is a native opencode agent used for scoped delegated runs.
	// It does not depend on the person's global configuration, whose default
	// agent may not exist in the worker's generated configuration.
	workerAgent = "build"
)

var _ run_flow.Provider = (*Provider)(nil)

// Provider implements run_flow.Provider using either the local `opencode` CLI
// or the OpenCode Zen HTTP API.
type Provider struct {
	BinaryPath string
	APIKey     string
	Mode       string // "cli" or "api"; empty prefers CLI when installed, then API
	BaseURL    string
	HTTPClient *http.Client
	ExtraEnv   []string
	Timeout    time.Duration
}

// New returns a new OpenCode provider instance.
func New() *Provider {
	return &Provider{
		BaseURL: defaultAPIBaseURL,
		HTTPClient: &http.Client{
			Timeout: 2 * time.Minute,
		},
	}
}

// NewWithConfig returns a new OpenCode provider configured with an optional
// API key and preferred transport mode ("cli" or "api").
func NewWithConfig(apiKey, mode string) *Provider {
	p := New()
	p.APIKey = strings.TrimSpace(apiKey)
	p.Mode = strings.ToLower(strings.TrimSpace(mode))
	if p.APIKey != "" {
		p.ExtraEnv = []string{"OPENCODE_API_KEY=" + p.APIKey}
	}
	return p
}

// NewWithBinary returns a new OpenCode provider targeting a specific binary path.
func NewWithBinary(path string) *Provider {
	p := New()
	p.BinaryPath = path
	return p
}

// Name satisfies run_flow.Provider.
func (p *Provider) Name() string {
	return ProviderName
}

// CountChangedLines satisfies run_flow.Provider.
func (p *Provider) CountChangedLines(original, corrected string) int {
	return textutil.CountChangedLines(original, corrected)
}

// ReadsWorkspace satisfies run_flow.WorkspaceReader.
// In CLI mode, `opencode` runs in the workspace and can read files directly;
// in pure HTTP API mode without CLI, it does not.
func (p *Provider) ReadsWorkspace() bool {
	if p.Mode == "api" {
		return false
	}
	_, err := p.resolveBinary()
	return err == nil
}

// Complete executes the request using the configured transport mode ("cli" or "api").
func (p *Provider) Complete(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	if p.Mode == "api" {
		if strings.TrimSpace(p.APIKey) != "" {
			return p.completeAPI(ctx, req)
		}
		if bin, err := p.resolveBinary(); err == nil {
			return p.completeCLI(ctx, bin, req)
		}
		return p.completeAPI(ctx, req)
	}

	bin, err := p.resolveBinary()
	if err == nil {
		return p.completeCLI(ctx, bin, req)
	}
	if strings.TrimSpace(p.APIKey) != "" {
		return p.completeAPI(ctx, req)
	}
	return run_flow.ProviderResponse{}, err
}

func normalizeModel(model string) string {
	m := strings.TrimSpace(model)
	if m == "" {
		return defaultModel
	}
	if !strings.Contains(m, "/") {
		return "opencode/" + m
	}
	return m
}

func normalizeAPIModel(model string) string {
	m := strings.TrimSpace(model)
	if m == "" {
		m = defaultModel
	}
	return strings.TrimPrefix(m, "opencode/")
}

// completeCLI executes `opencode run [--standalone --agent build] --format json --model <provider/model> [prompt]`.
// When the request carries capability records, the worker runs against a
// minimal materialized configuration (see materializer.go); otherwise the
// arguments and environment are identical to a profile-less run.
func (p *Provider) completeCLI(ctx context.Context, bin string, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	model := normalizeModel(req.Model)
	prompt := req.Prompt
	if req.Lens != "" {
		prompt = textutil.WrapLensPrompt(req.Lens, prompt)
	}

	var materialized *materializedCapabilities
	if req.CapabilityRecords != nil {
		m, err := materializeCapabilities(req.WorkspaceDir, req.CapabilityRecords)
		if err != nil {
			return run_flow.ProviderResponse{}, err
		}
		defer func() { _ = m.Cleanup() }()
		materialized = &m
	}

	args := []string{
		"run",
	}
	if materialized != nil {
		args = append(args, "--standalone", "--agent", workerAgent)
	}
	args = append(args, "--format", "json", "--model", model)
	if req.SessionID != "" {
		args = append(args, "--session", req.SessionID)
	}
	args = append(args, prompt)

	env := p.ExtraEnv
	if materialized != nil {
		env = withEnvOverrides(append(os.Environ(), p.ExtraEnv...), materialized.Env)
	}

	res, err := cliexec.Run(ctx, cliexec.Spec{
		Bin:        bin,
		Args:       args,
		Env:        env,
		Dir:        req.WorkspaceDir,
		Timeout:    p.Timeout,
		LiveWriter: req.LiveWriter,
	})
	if err != nil {
		if runErr, ok := err.(*cliexec.RunError); ok {
			if runErr.Kind == cliexec.KindTimeout {
				return run_flow.ProviderResponse{}, fmt.Errorf("opencode execution timed out: %w", runErr.Err)
			}
			if runErr.Kind == cliexec.KindCanceled {
				return run_flow.ProviderResponse{}, fmt.Errorf("opencode execution canceled: %w", runErr.Err)
			}
			errMsg := strings.TrimSpace(runErr.Stderr)
			if errMsg == "" {
				errMsg = strings.TrimSpace(runErr.Stdout)
			}
			return run_flow.ProviderResponse{}, fmt.Errorf("opencode execution failed (%w): %s", runErr.Err, errMsg)
		}
		return run_flow.ProviderResponse{}, err
	}

	resp := parseCLIOutput([]byte(res.Stdout), req.SessionID)
	resp.DurationMs = res.Duration.Milliseconds()
	if len(req.Lenses) > 0 {
		findings, parseErr := textutil.ParseFindingsForLenses(req.Lenses, resp.Output)
		if parseErr != nil {
			resp.FindingsParseError = parseErr.Error()
		} else {
			resp.Findings = findings
		}
	} else if req.Lens != "" {
		findings, parseErr := textutil.ParseFindings(req.Lens, resp.Output)
		if parseErr != nil {
			resp.FindingsParseError = parseErr.Error()
		} else {
			resp.Findings = findings
		}
	}
	return resp, nil
}

// withEnvOverrides returns base with every entry whose key appears in
// overrides removed, followed by overrides. Passing duplicates to the
// child would not work: libc getenv returns the first match, silently
// shadowing the override.
func withEnvOverrides(base, overrides []string) []string {
	keys := make(map[string]struct{}, len(overrides))
	for _, entry := range overrides {
		if key, _, ok := strings.Cut(entry, "="); ok {
			keys[key] = struct{}{}
		}
	}
	merged := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		if key, _, ok := strings.Cut(entry, "="); ok {
			if _, drop := keys[key]; drop {
				continue
			}
		}
		merged = append(merged, entry)
	}
	return append(merged, overrides...)
}

// parseCLIOutput handles both single-JSON responses and NDJSON event streams
// emitted by `opencode run --format json`, falling back to raw text.
func parseCLIOutput(raw []byte, reqSessionID string) run_flow.ProviderResponse {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return run_flow.ProviderResponse{}
	}

	var single struct {
		Output    string `json:"output"`
		Text      string `json:"text"`
		Content   string `json:"content"`
		SessionID string `json:"sessionID"`
		Session   string `json:"sessionId"`
		Usage     struct {
			InputTokens  *int     `json:"inputTokens"`
			OutputTokens *int     `json:"outputTokens"`
			PromptTokens *int     `json:"prompt_tokens"`
			CompTokens   *int     `json:"completion_tokens"`
			Cost         *float64 `json:"cost"`
		} `json:"usage"`
	}
	if err := json.Unmarshal([]byte(trimmed), &single); err == nil {
		out := firstNonEmpty(single.Output, single.Text, single.Content)
		sess := firstNonEmpty(single.SessionID, single.Session)
		if out != "" || sess != "" {
			inTok, outTok, cost := 0, 0, 0.0
			measuredIn, measuredOut, measuredCost := false, false, false
			if single.Usage.InputTokens != nil {
				inTok, measuredIn = *single.Usage.InputTokens, true
			} else if single.Usage.PromptTokens != nil {
				inTok, measuredIn = *single.Usage.PromptTokens, true
			}
			if single.Usage.OutputTokens != nil {
				outTok, measuredOut = *single.Usage.OutputTokens, true
			} else if single.Usage.CompTokens != nil {
				outTok, measuredOut = *single.Usage.CompTokens, true
			}
			if single.Usage.Cost != nil {
				cost, measuredCost = *single.Usage.Cost, true
			}
			return run_flow.ProviderResponse{
				Output:            strings.TrimSpace(out),
				TokensIn:          inTok,
				TokensOut:         outTok,
				CostUSD:           cost,
				TokensInMeasured:  boolPtr(measuredIn),
				TokensOutMeasured: boolPtr(measuredOut),
				CostMeasured:      boolPtr(measuredCost),
				SessionID:         sess,
				SessionResumed:    reqSessionID != "" && reqSessionID == sess,
			}
		}
	}

	// Parse NDJSON event lines emitted by `opencode run --format json`.
	var textParts []string
	var sessionID string
	var tokensIn, tokensOut int
	var totalCost float64
	var measuredIn, measuredOut, measuredCost bool
	parsedAnyEvent := false

	for _, line := range strings.Split(trimmed, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var evt struct {
			Type      string   `json:"type"`
			Text      string   `json:"text"`
			Output    string   `json:"output"`
			SessionID string   `json:"sessionID"`
			Session   string   `json:"sessionId"`
			Cost      *float64 `json:"cost"`
			Part      struct {
				Type   string   `json:"type"`
				Text   string   `json:"text"`
				Cost   *float64 `json:"cost"`
				Tokens struct {
					Input  *int `json:"input"`
					Output *int `json:"output"`
				} `json:"tokens"`
			} `json:"part"`
			Tokens struct {
				Input  *int `json:"input"`
				Output *int `json:"output"`
			} `json:"tokens"`
		}
		if err := json.Unmarshal([]byte(line), &evt); err != nil {
			continue
		}
		parsedAnyEvent = true
		if s := firstNonEmpty(evt.SessionID, evt.Session); s != "" {
			sessionID = s
		}
		if t := firstNonEmpty(evt.Part.Text, evt.Text, evt.Output); t != "" {
			textParts = append(textParts, t)
		}
		// OpenCode NDJSON events can report tokens in `part.tokens` or `tokens`.
		// Captured multi-turn output shows input is reported per step, so sum the
		// step values just as generated output is accumulated.
		inCandidate := 0
		if evt.Part.Tokens.Input != nil {
			inCandidate = *evt.Part.Tokens.Input
			measuredIn = true
		}
		if evt.Tokens.Input != nil {
			if *evt.Tokens.Input > inCandidate {
				inCandidate = *evt.Tokens.Input
			}
			measuredIn = true
		}
		tokensIn += inCandidate

		outDelta := 0
		if evt.Part.Tokens.Output != nil {
			outDelta += *evt.Part.Tokens.Output
			measuredOut = true
		}
		if evt.Tokens.Output != nil {
			outDelta += *evt.Tokens.Output
			measuredOut = true
		}
		tokensOut += outDelta

		costDelta := 0.0
		if evt.Part.Cost != nil {
			costDelta += *evt.Part.Cost
			measuredCost = true
		}
		if evt.Cost != nil {
			costDelta += *evt.Cost
			measuredCost = true
		}
		totalCost += costDelta
	}

	if parsedAnyEvent && len(textParts) > 0 {
		return run_flow.ProviderResponse{
			Output:            strings.TrimSpace(strings.Join(textParts, "")),
			TokensIn:          tokensIn,
			TokensOut:         tokensOut,
			CostUSD:           totalCost,
			TokensInMeasured:  boolPtr(measuredIn),
			TokensOutMeasured: boolPtr(measuredOut),
			CostMeasured:      boolPtr(measuredCost),
			SessionID:         sessionID,
			SessionResumed:    reqSessionID != "" && reqSessionID == sessionID,
		}
	}

	return run_flow.ProviderResponse{
		Output:            trimmed,
		TokensInMeasured:  boolPtr(false),
		TokensOutMeasured: boolPtr(false),
		CostMeasured:      boolPtr(false),
	}
}

func boolPtr(value bool) *bool { return &value }

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type openCodeAPIRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
}

type openCodeAPIChoice struct {
	Message chatMessage `json:"message"`
}

type openCodeAPIUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

type openCodeAPIResponse struct {
	Choices []openCodeAPIChoice `json:"choices"`
	Usage   openCodeAPIUsage    `json:"usage"`
}

// completeAPI executes the request against the OpenCode Zen HTTP API.
func (p *Provider) completeAPI(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	if strings.TrimSpace(p.APIKey) == "" {
		return run_flow.ProviderResponse{
			StopReason: "auth_error: OPENCODE_API_KEY is not configured",
		}, fmt.Errorf("opencode: api key is required for API mode")
	}

	prompt := req.Prompt
	if req.Lens != "" {
		prompt = textutil.WrapLensPrompt(req.Lens, prompt)
	}

	messages := make([]chatMessage, 0, len(req.History)+1)
	for _, turn := range req.History {
		role := "user"
		if turn.Role == "assistant" {
			role = "assistant"
		}
		messages = append(messages, chatMessage{Role: role, Content: turn.Content})
	}
	messages = append(messages, chatMessage{Role: "user", Content: prompt})

	payload := openCodeAPIRequest{
		Model:    normalizeAPIModel(req.Model),
		Messages: messages,
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return run_flow.ProviderResponse{}, fmt.Errorf("opencode marshal error: %w", err)
	}

	url := p.BaseURL
	if url == "" {
		url = defaultAPIBaseURL
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return run_flow.ProviderResponse{}, fmt.Errorf("opencode request creation error: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+p.APIKey)

	client := p.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Minute}
	}

	start := time.Now()
	resp, err := client.Do(httpReq)
	duration := time.Since(start)
	if err != nil {
		return run_flow.ProviderResponse{
			DurationMs: duration.Milliseconds(),
			StopReason: fmt.Sprintf("network_error: %v", err),
		}, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return run_flow.ProviderResponse{
			DurationMs: duration.Milliseconds(),
		}, fmt.Errorf("opencode read error: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return run_flow.ProviderResponse{
			DurationMs: duration.Milliseconds(),
			StopReason: fmt.Sprintf("api_error_%d", resp.StatusCode),
		}, fmt.Errorf("opencode API HTTP %d: %s", resp.StatusCode, string(respBytes))
	}

	var apiResp openCodeAPIResponse
	if err := json.Unmarshal(respBytes, &apiResp); err != nil {
		return run_flow.ProviderResponse{
			DurationMs: duration.Milliseconds(),
			StopReason: "parse_error",
		}, fmt.Errorf("opencode parse error: %w", err)
	}

	if len(apiResp.Choices) == 0 {
		return run_flow.ProviderResponse{
			DurationMs: duration.Milliseconds(),
			StopReason: "empty_choices",
		}, fmt.Errorf("opencode returned empty choices")
	}

	outputText := strings.TrimSpace(apiResp.Choices[0].Message.Content)
	providerResp := run_flow.ProviderResponse{
		Output:     outputText,
		TokensIn:   apiResp.Usage.PromptTokens,
		TokensOut:  apiResp.Usage.CompletionTokens,
		DurationMs: duration.Milliseconds(),
	}
	if len(req.Lenses) > 0 {
		findings, parseErr := textutil.ParseFindingsForLenses(req.Lenses, outputText)
		if parseErr != nil {
			providerResp.FindingsParseError = parseErr.Error()
		} else {
			providerResp.Findings = findings
		}
	} else if req.Lens != "" {
		findings, parseErr := textutil.ParseFindings(req.Lens, outputText)
		if parseErr != nil {
			providerResp.FindingsParseError = parseErr.Error()
		} else {
			providerResp.Findings = findings
		}
	}
	return providerResp, nil
}

// ResolveBinary locates the `opencode` executable.
func (p *Provider) ResolveBinary() (string, error) {
	return p.resolveBinary()
}

func (p *Provider) resolveBinary() (string, error) {
	if p.BinaryPath != "" {
		if _, err := os.Stat(p.BinaryPath); err == nil {
			return p.BinaryPath, nil
		}
		return "", fmt.Errorf("opencode binary not found at %q", p.BinaryPath)
	}

	if bin, err := cliexec.ResolveBinary(p.BinaryPath, "opencode"); err == nil {
		return bin, nil
	}

	home, err := os.UserHomeDir()
	if err == nil {
		for _, dir := range []string{
			filepath.Join(home, ".opencode", "bin"),
			filepath.Join(home, ".local", "bin"),
		} {
			for _, candidate := range executable.Candidates(dir, "opencode") {
				if _, err := os.Stat(candidate); err == nil {
					return candidate, nil
				}
			}
		}
	}

	return "", fmt.Errorf("opencode CLI binary not found in PATH or standard installation locations")
}
