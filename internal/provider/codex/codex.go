// Package codex implements the provider.Provider adapter for the
// OpenAI Codex CLI (codex).
package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/provider"
	"github.com/yan2005dris-afk/pandorx/internal/provider/cliexec"
	"github.com/yan2005dris-afk/pandorx/internal/provider/textutil"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
	"github.com/yan2005dris-afk/pandorx/internal/storage"
)

const (
	// ProviderName is the canonical name of the codex provider.
	ProviderName = "codex"

	// defaultModel is the fallback model when none is specified.
	defaultModel = "gpt-5.5"
)

// Provider implements provider.Provider against the Codex CLI.
type Provider struct {
	BinaryPath string
	ExtraEnv   []string
	Timeout    time.Duration
}

// New returns a new codex provider instance.
func New() *Provider {
	return &Provider{}
}

// NewWithBinary returns a new codex provider targeting a specific binary path.
func NewWithBinary(path string) *Provider {
	return &Provider{BinaryPath: path}
}

// Name satisfies provider.Provider.
func (p *Provider) Name() string {
	return ProviderName
}

// ReadsWorkspace satisfies provider.WorkspaceReader: codex runs in the workspace
// and inspects/modifies repository files.
func (p *Provider) ReadsWorkspace() bool {
	return true
}

// Complete executes `codex exec --json` and parses JSONL events to extract
// the final assistant response text and provider-reported usage.
//
// The adapter collects completed agent-message items and uses the final
// `turn.completed` event for token counts. Non-final events (progress,
// tool use, etc.) are ignored for response text. The extracted response
// text is passed to the lens-finding parser; token/cost metrics are carried
// with measurement provenance.
func (p *Provider) Complete(ctx context.Context, req provider.ProviderRequest) (provider.ProviderResponse, error) {
	bin, err := p.resolveBinary()
	if err != nil {
		return provider.ProviderResponse{}, err
	}

	materialized, err := materializeCapabilities(req.WorkspaceDir, req.CapabilityRecords)
	if err != nil {
		return provider.ProviderResponse{}, err
	}
	defer func() { _ = materialized.Cleanup() }()

	prompt := req.Prompt
	if req.Lens != "" {
		prompt = textutil.WrapLensPrompt(req.Lens, prompt)
	}

	args := []string{
		"exec",
		"--json", // request JSONL output
		"--config", `approval_policy="never"`,
	}
	if storageRoot := strings.TrimSpace(storage.DefaultStorageRoot()); storageRoot != "" {
		args = append(args, "--add-dir", storageRoot)
	}
	args = append(args, materialized.Args...)
	if strings.TrimSpace(req.Model) != "" {
		args = append(args, "--model", strings.TrimSpace(req.Model))
	}

	if req.SessionID != "" {
		args = append(args, "resume", req.SessionID)
	}

	// Codex reads the prompt from stdin when it is omitted from the
	// argument list: the prompt does not hit the limits of argv, and one
	// that starts with "-" is not read as a flag.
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
		if runErr, ok := err.(*cliexec.RunError); ok {
			if runErr.Kind == cliexec.KindTimeout {
				return provider.ProviderResponse{}, fmt.Errorf("codex: execution timed out after %s: %w", p.Timeout, runErr.Err)
			}
			if runErr.Kind == cliexec.KindCanceled {
				return provider.ProviderResponse{}, fmt.Errorf("codex: execution canceled: %w", runErr.Err)
			}
			errMsg := strings.TrimSpace(runErr.Stderr)
			if errMsg == "" {
				errMsg = strings.TrimSpace(runErr.Stdout)
			}
			return provider.ProviderResponse{}, fmt.Errorf("codex: execution failed (%w): %s", runErr.Err, errMsg)
		}
		return provider.ProviderResponse{}, err
	}

	output := res.Stdout

	// Codex JSONL format: each line is an event with a "type" field.
	// The final assistant text comes from completed agent_message items;
	// turn.completed carries the authoritative usage for this turn.
	var inTokens, outTokens int
	var cost float64
	var measuredIn, measuredOut, measuredCost bool
	responseText := ""
	recognizedJSONLEvent := false

	lines := strings.Split(string(output), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var event struct {
			Type  string          `json:"type"`
			Usage json.RawMessage `json:"usage,omitempty"`
			Item  struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"item,omitempty"`
		}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			// Skip malformed lines
			continue
		}
		switch event.Type {
		case "thread.started", "turn.started", "item.started", "item.updated", "item.completed", "turn.completed", "turn.failed", "error":
			recognizedJSONLEvent = true
		default:
			continue
		}
		if event.Type == "item.completed" && event.Item.Type == "agent_message" {
			responseText = event.Item.Text
		}
		if event.Type == "turn.completed" && event.Usage != nil {
			var usage struct {
				InputTokens  *int `json:"input_tokens"`
				OutputTokens *int `json:"output_tokens"`
			}
			if err := json.Unmarshal(event.Usage, &usage); err == nil {
				if usage.InputTokens != nil {
					inTokens, measuredIn = *usage.InputTokens, true
				}
				if usage.OutputTokens != nil {
					outTokens, measuredOut = *usage.OutputTokens, true
				}
			}
		}
	}
	if !recognizedJSONLEvent {
		// Preserve compatibility with plain-text and structured-output responses
		// from older or test CLIs that do not emit JSONL event records.
		responseText = string(output)
	}

	// Parse findings from the extracted response text (not the event JSON)
	var findings []orchestration.Finding
	var findingsParseError string
	if len(req.Lenses) > 0 {
		parsed, parseErr := textutil.ParseFindingsForLenses(req.Lenses, responseText)
		if parseErr != nil {
			findingsParseError = parseErr.Error()
		} else {
			findings = parsed
		}
	} else if req.Lens != "" {
		parsed, parseErr := textutil.ParseFindings(req.Lens, responseText)
		if parseErr != nil {
			findingsParseError = parseErr.Error()
		} else {
			findings = parsed
		}
	}

	return provider.ProviderResponse{
		Output:             responseText,
		TokensIn:           inTokens,
		TokensOut:          outTokens,
		CostUSD:            cost,
		TokensInMeasured:   ptr(measuredIn),
		TokensOutMeasured:  ptr(measuredOut),
		CostMeasured:       ptr(measuredCost),
		Findings:           findings,
		FindingsParseError: findingsParseError,
		DurationMs:         res.Duration.Milliseconds(),
		SessionID:          req.SessionID,
	}, nil
}

// CountChangedLines satisfies provider.Provider interface.
func (p *Provider) CountChangedLines(original, corrected string) int {
	return textutil.CountChangedLines(original, corrected)
}

// ResolveBinary locates the codex executable.
func (p *Provider) ResolveBinary() (string, error) {
	return p.resolveBinary()
}

func (p *Provider) resolveBinary() (string, error) {
	if p.BinaryPath != "" {
		if _, err := os.Stat(p.BinaryPath); err != nil {
			return "", fmt.Errorf("codex: pinned binary %q: %w", p.BinaryPath, err)
		}
		return p.BinaryPath, nil
	}
	path, err := cliexec.ResolveBinary(p.BinaryPath, "codex")
	if err != nil {
		return "", fmt.Errorf("codex: binary not found in PATH (install codex or pin BinaryPath): %w", err)
	}
	abs, _ := filepath.Abs(path)
	return abs, nil
}

// ptr returns a pointer to the given value.
func ptr[V any](v V) *V { return &v }

var _ provider.Provider = (*Provider)(nil)
