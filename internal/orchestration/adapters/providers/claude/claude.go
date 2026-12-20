// Package claude implements the run_flow.Provider adapter for Anthropic's
// Claude Code CLI. The adapter shells out to the `claude` binary in
// JSON output mode and extracts provider-reported token usage and cost.
//
// Invocation shape:
//
//	claude --print --output-format json --model <model> [--session-id <uuid> | --resume <uuid>] < prompt
//
// The prompt travels on stdin: print mode reads it from there, and the
// argument list stays clear of the limits of argv and of a prompt that starts
// with "-". The session flags keep the conversation in one place: the first
// turn opens a session with a known id and every later turn resumes it.
//
// The adapter unwraps the JSON result envelope to extract the assistant's
// response text, token usage, and provider-reported total cost. The response
// text is passed to the lens-finding parser; token/cost metrics are carried
// in ProviderResponse with measurement provenance flags.
//
// A future v0.3 can switch to --output-format json + --json-schema once we
// need provider-enforced structure.
package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/cliexec"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/textutil"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

const (
	// ProviderName is the adapter's stable identifier.
	ProviderName = "claude"
)

var _ run_flow.Provider = (*Provider)(nil)

// Provider implements run_flow.Provider against the Claude Code CLI.
type Provider struct {
	// BinaryPath is the absolute path to the `claude` binary. Empty
	// means "look up via exec.LookPath".
	BinaryPath string

	// ExtraEnv is appended to the subprocess environment; useful for
	// ANTHROPIC_API_KEY overrides or sandbox hooks in tests.
	ExtraEnv []string

	// Timeout caps each subprocess invocation. Zero means no timeout.
	Timeout time.Duration
}

// New returns a Provider that resolves `claude` via PATH.
func New() *Provider { return &Provider{} }

// NewWithBinary returns a Provider pinned to a specific binary path; useful
// for tests that ship a mock claude binary in a tempdir.
func NewWithBinary(path string) *Provider {
	return &Provider{BinaryPath: path}
}

// NewWithAPIKey returns a Provider that runs the CLI with the given
// credential in the environment.
//
// The credential that the configuration of the machine holds is the
// credential the runtime runs with: a key that is stored somewhere else is a
// key nobody uses.
func NewWithAPIKey(key string) *Provider {
	p := &Provider{}
	if strings.TrimSpace(key) != "" {
		p.ExtraEnv = []string{"ANTHROPIC_API_KEY=" + key}
	}
	return p
}

// Name satisfies run_flow.Provider.
func (p *Provider) Name() string { return ProviderName }

// ReadsWorkspace satisfies run_flow.WorkspaceReader: claude runs with the
// project at hand and can read its files.
func (p *Provider) ReadsWorkspace() bool { return true }

// Complete runs `claude --print --output-format json` with the supplied prompt
// and returns the model's textual output, token usage, and provider-reported
// cost. The JSON result envelope is unwrapped before passing text to the
// lens-finding parser. Token and cost metrics are carried with measurement
// provenance so "measured 0" is distinguishable from "not measured".
func (p *Provider) Complete(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	bin, err := p.resolveBinary()
	if err != nil {
		return run_flow.ProviderResponse{}, err
	}

	prompt := req.Prompt
	var findings []orchestration.Finding
	var findingsParseError string
	if req.Lens != "" {
		prompt = textutil.WrapLensPrompt(req.Lens, prompt)
	}

	materialized, err := materializeCapabilities(req.WorkspaceDir, req.CapabilityRecords)
	if err != nil {
		return run_flow.ProviderResponse{}, err
	}

	sessionID := req.SessionID
	resumed := sessionID != ""
	if !resumed {
		sessionID, err = newSessionID()
		if err != nil {
			return run_flow.ProviderResponse{}, err
		}
	}

	args := []string{"--print", "--output-format", "json", "--model", req.Model}
	args = append(args, materialized.Args...)
	if resumed {
		args = append(args, "--resume", sessionID)
	} else {
		args = append(args, "--session-id", sessionID)
	}

	res, err := cliexec.Run(ctx, cliexec.Spec{
		Bin:        bin,
		Args:       args,
		Stdin:      prompt,
		Env:        p.ExtraEnv,
		Dir:        req.WorkspaceDir,
		Timeout:    p.Timeout,
		LiveWriter: req.LiveWriter,
	})
	if err != nil {
		// The answer carries no session id: a resume that failed (the
		// session is unknown to the CLI) must not be retried in a loop, and
		// the harness opens a fresh session on the next turn.
		if runErr, ok := err.(*cliexec.RunError); ok {
			if runErr.Kind == cliexec.KindTimeout {
				return run_flow.ProviderResponse{}, fmt.Errorf("claude: timeout after %s", p.Timeout)
			}
			if resumed && resumeExpired(runErr.Stdout, runErr.Stderr) {
				// The CLI said the conversation no longer exists: the failure
				// is typed as expired so the owner retires the handle instead
				// of resending it (ADR 0048 D7).
				return run_flow.ProviderResponse{}, &orchestration.SessionError{
					Kind:     orchestration.ErrSessionExpired,
					ID:       orchestration.RedactProviderSessionID(sessionID),
					Provider: req.Provider, Model: req.Model,
					Reason: "the provider no longer knows the session",
				}
			}
			// Claude Code often emits the diagnostic on stdout (e.g.
			// "Not logged in · Please run /login"). Include both streams in
			// the error message so users can see what failed.
			return run_flow.ProviderResponse{}, fmt.Errorf("claude: %w (stderr=%q, stdout=%q)",
				runErr.Err, strings.TrimSpace(runErr.Stderr), strings.TrimSpace(runErr.Stdout))
		}
		return run_flow.ProviderResponse{}, err
	}

	output := res.Stdout

	// Unwrap the JSON result envelope to extract response text, tokens, and cost.
	var jsonResp struct {
		Type        string   `json:"type"`
		Result      *string  `json:"result"`
		TotalCostUS *float64 `json:"total_cost_usd"`
		Usage       struct {
			InputTokens              *int `json:"input_tokens"`
			CacheCreationInputTokens *int `json:"cache_creation_input_tokens"`
			CacheReadInputTokens     *int `json:"cache_read_input_tokens"`
			OutputTokens             *int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal([]byte(output), &jsonResp); err == nil && jsonResp.Type == "result" && jsonResp.Result != nil {
		inTokens, outTokens, cost := 0, 0, 0.0
		measuredIn, measuredOut, measuredCost := false, false, false
		if jsonResp.Usage.InputTokens != nil {
			inTokens, measuredIn = *jsonResp.Usage.InputTokens, true
		}
		if jsonResp.Usage.CacheCreationInputTokens != nil {
			inTokens += *jsonResp.Usage.CacheCreationInputTokens
			measuredIn = true
		}
		if jsonResp.Usage.CacheReadInputTokens != nil {
			inTokens += *jsonResp.Usage.CacheReadInputTokens
			measuredIn = true
		}
		if jsonResp.Usage.OutputTokens != nil {
			outTokens, measuredOut = *jsonResp.Usage.OutputTokens, true
		}
		if jsonResp.TotalCostUS != nil {
			cost, measuredCost = *jsonResp.TotalCostUS, true
		}

		// If lenses are provided, parse findings from the unwrapped response text
		if len(req.Lenses) > 0 {
			parsed, parseErr := textutil.ParseFindingsForLenses(req.Lenses, *jsonResp.Result)
			if parseErr != nil {
				findingsParseError = parseErr.Error()
			} else {
				findings = parsed
			}
		} else if req.Lens != "" {
			// For lens calls the answer has to be readable as findings.
			parsed, parseErr := textutil.ParseFindings(req.Lens, *jsonResp.Result)
			if parseErr != nil {
				findingsParseError = parseErr.Error()
			} else {
				findings = parsed
			}
		}

		return run_flow.ProviderResponse{
			Output:             *jsonResp.Result,
			TokensIn:           inTokens,
			TokensOut:          outTokens,
			CostUSD:            cost,
			TokensInMeasured:   ptr(measuredIn),
			TokensOutMeasured:  ptr(measuredOut),
			CostMeasured:       ptr(measuredCost),
			Findings:           findings,
			FindingsParseError: findingsParseError,
			DurationMs:         res.Duration.Milliseconds(),
			SessionID:          sessionID,
			SessionResumed:     resumed,
		}, nil
	}

	// Fallback: if JSON parsing fails or envelope is unexpected, treat stdout as plain text
	// and parse findings from it (preserving existing behavior for backward compatibility).
	if len(req.Lenses) > 0 {
		parsed, parseErr := textutil.ParseFindingsForLenses(req.Lenses, output)
		if parseErr != nil {
			findingsParseError = parseErr.Error()
		} else {
			findings = parsed
		}
	} else if req.Lens != "" {
		parsed, parseErr := textutil.ParseFindings(req.Lens, output)
		if parseErr != nil {
			findingsParseError = parseErr.Error()
		} else {
			findings = parsed
		}
	}

	return run_flow.ProviderResponse{
		Output:             output,
		TokensIn:           0,
		TokensOut:          0,
		CostUSD:            0,
		TokensInMeasured:   ptr(false),
		TokensOutMeasured:  ptr(false),
		CostMeasured:       ptr(false),
		Findings:           findings,
		FindingsParseError: findingsParseError,
		DurationMs:         res.Duration.Milliseconds(),
		SessionID:          sessionID,
		SessionResumed:     resumed,
	}, nil
}

// ptr returns a pointer to the given value.
func ptr[V any](v V) *V { return &v }

// resumeExpired reports whether the CLI said the session it was asked to
// resume no longer exists. Claude Code prints "No conversation found with
// session ID ..." when it forgot the conversation; the phrase is matched
// case-insensitively over both streams because the CLI writes it to either.
func resumeExpired(stdout, stderr string) bool {
	return strings.Contains(strings.ToLower(stdout+"\n"+stderr), "no conversation found")
}

// CountChangedLines satisfies run_flow.Provider.
func (p *Provider) CountChangedLines(prev, curr string) int {
	return textutil.CountChangedLines(prev, curr)
}

// ResolveBinary returns the absolute path of the claude binary the provider
// would run, or an error when there is none. It lets a caller ask whether the
// provider is usable on this machine before offering it.
func (p *Provider) ResolveBinary() (string, error) { return p.resolveBinary() }

// resolveBinary looks up the `claude` binary unless the provider was
// pinned to a specific path.
func (p *Provider) resolveBinary() (string, error) {
	if p.BinaryPath != "" {
		if _, err := os.Stat(p.BinaryPath); err != nil {
			return "", fmt.Errorf("claude: pinned binary %q: %w", p.BinaryPath, err)
		}
		return p.BinaryPath, nil
	}
	path, err := cliexec.ResolveBinary(p.BinaryPath, "claude")
	if err != nil {
		return "", fmt.Errorf("claude: binary not found in PATH (install Claude Code or pin BinaryPath): %w", err)
	}
	abs, _ := filepath.Abs(path)
	return abs, nil
}
