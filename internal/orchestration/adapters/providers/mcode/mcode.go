// Package mcode implements the run_flow.Provider adapter for the
// MiniMax Code CLI (mcode).
package mcode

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
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/executable"
)

const (
	// ProviderName is the canonical name of the mcode provider.
	ProviderName = "mcode"

	// defaultModel is the fallback model when none is specified.
	defaultModel = "minimax/MiniMax-M3"
)

// Provider implements run_flow.Provider using the local `mcode` CLI.
type Provider struct {
	BinaryPath string
	ExtraEnv   []string
	Timeout    time.Duration
}

// New returns a new mcode provider instance.
func New() *Provider {
	return &Provider{}
}

// NewWithBinary returns a new mcode provider targeting a specific binary path.
func NewWithBinary(path string) *Provider {
	return &Provider{BinaryPath: path}
}

// Name satisfies run_flow.Provider.
func (p *Provider) Name() string {
	return ProviderName
}

// CountChangedLines satisfies run_flow.Provider interface.
func (p *Provider) CountChangedLines(original, corrected string) int {
	return textutil.CountChangedLines(original, corrected)
}

// ReadsWorkspace satisfies run_flow.WorkspaceReader.
func (p *Provider) ReadsWorkspace() bool {
	return true
}

type mcodeExecResult struct {
	SchemaVersion int    `json:"schemaVersion"`
	Type          string `json:"type"`
	RunID         string `json:"runId"`
	SessionID     string `json:"sessionId"`
	Status        string `json:"status"`
	Output        string `json:"output"`
	Usage         struct {
		InputTokens  int `json:"inputTokens"`
		OutputTokens int `json:"outputTokens"`
		TotalTokens  int `json:"totalTokens"`
	} `json:"usage"`
}

// Complete executes `mcode exec` with JSON output format.
func (p *Provider) Complete(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	bin, err := p.resolveBinary()
	if err != nil {
		return run_flow.ProviderResponse{}, err
	}

	materialized, err := materializeCapabilities(req.WorkspaceDir, req.CapabilityRecords)
	if err != nil {
		return run_flow.ProviderResponse{}, err
	}
	defer func() { _ = materialized.Cleanup() }()

	model := req.Model
	if strings.TrimSpace(model) == "" {
		model = defaultModel
	} else if !strings.Contains(model, "/") {
		model = "minimax/" + model
	}

	prompt := req.Prompt
	if req.Lens != "" {
		prompt = fmt.Sprintf("[%s lens]\n%s", req.Lens, prompt)
	}

	args := []string{
		"exec",
		"--output-format", "json",
		"--model", model,
		"--input", "-",
	}
	args = append(args, materialized.Args...)

	if req.SessionID != "" {
		args = append(args, "--session", req.SessionID)
	}

	result, err := cliexec.Run(ctx, cliexec.Spec{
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
				return run_flow.ProviderResponse{}, fmt.Errorf("mcode execution timed out: %w", runErr.Err)
			}
			if runErr.Kind == cliexec.KindCanceled {
				return run_flow.ProviderResponse{}, fmt.Errorf("mcode execution canceled: %w", runErr.Err)
			}
			errMsg := strings.TrimSpace(runErr.Stderr)
			if errMsg == "" {
				errMsg = strings.TrimSpace(runErr.Stdout)
			}
			return run_flow.ProviderResponse{}, fmt.Errorf("mcode execution failed (%w): %s", runErr.Err, errMsg)
		}
		return run_flow.ProviderResponse{}, err
	}

	var res mcodeExecResult
	if err := json.Unmarshal([]byte(result.Stdout), &res); err != nil {
		return run_flow.ProviderResponse{
			Output: strings.TrimSpace(result.Stdout),
		}, nil
	}

	return run_flow.ProviderResponse{
		Output:         strings.TrimSpace(res.Output),
		TokensIn:       res.Usage.InputTokens,
		TokensOut:      res.Usage.OutputTokens,
		CostUSD:        estimateCost(res.Usage.InputTokens, res.Usage.OutputTokens),
		SessionID:      res.SessionID,
		SessionResumed: req.SessionID != "" && req.SessionID == res.SessionID,
	}, nil
}

func estimateCost(tokensIn, tokensOut int) float64 {
	// Standard MiniMax M3 pricing: $0.20/1M input, $1.10/1M output
	return (float64(tokensIn)*0.20 + float64(tokensOut)*1.10) / 1000000.0
}

// ResolveBinary locates the mcode executable.
func (p *Provider) ResolveBinary() (string, error) {
	return p.resolveBinary()
}

func (p *Provider) resolveBinary() (string, error) {
	if p.BinaryPath != "" {
		if _, err := os.Stat(p.BinaryPath); err == nil {
			return p.BinaryPath, nil
		}
		return "", fmt.Errorf("mcode binary not found at %q", p.BinaryPath)
	}

	if bin, err := cliexec.ResolveBinary(p.BinaryPath, "mcode"); err == nil {
		return bin, nil
	}

	home, err := os.UserHomeDir()
	if err == nil {
		for _, dir := range []string{
			filepath.Join(home, ".minimax-code", "bin"),
			filepath.Join(home, ".minimax", "bin"),
			filepath.Join(home, ".local", "bin"),
		} {
			for _, candidate := range executable.Candidates(dir, "mcode") {
				if _, err := os.Stat(candidate); err == nil {
					return candidate, nil
				}
			}
		}
	}

	return "", fmt.Errorf("mcode CLI binary not found in PATH or standard installation locations")
}
