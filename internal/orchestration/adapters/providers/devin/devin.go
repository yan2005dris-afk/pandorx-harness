// Package devin implements the run_flow.Provider adapter for Cognition's
// Devin CLI (`devin`).
//
// Invocation shape:
//
//	devin [--model <model>] [-r <session>] --permission-mode <mode> --respect-workspace-trust false -p -- <prompt>
//
// Print mode (-p) makes the CLI non-interactive: it answers on stdout and
// exits. The prompt travels as the positional argument after `--`, so a
// prompt that starts with "-" is never read as a flag. The workspace trust
// check is skipped because print mode cannot show its prompt; the flag is for
// scripted runs only (plan D4).
//
// A later turn of the same conversation resumes the session with -r <id>. The
// adapter never invents that id: Devin assigns its own and print mode does not
// document printing it, so a first turn reports no session instead of a fake
// one (see session.go).
//
// Rate limits are not typed. Print mode exposes no HTTP status and no
// structured error, so a 429 cannot be proven from its output; the failure
// stays an ambiguous provider error and is never retried on a guess (S8).
//
// The adapter runs the CLI through cliexec: the private process tree, the
// job temporary directory and the timeout apply on Unix and on Windows alike.
package devin

import (
	"context"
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
	ProviderName = "devin"

	// DefaultPermissionMode is the permission mode of an unattended run when
	// none is configured. Devin accepts it as an alias of "dangerous": every
	// permission prompt is auto-approved. It is only acceptable because a Job
	// runs inside an isolated worktree (plan D1); the hardened alternative is
	// "autonomous" with --sandbox.
	DefaultPermissionMode = "bypass"
)

var _ run_flow.Provider = (*Provider)(nil)

// Provider implements run_flow.Provider against the Devin CLI.
type Provider struct {
	// BinaryPath is the absolute path to the `devin` binary. Empty means
	// "look up via exec.LookPath".
	BinaryPath string

	// PermissionMode overrides DefaultPermissionMode. Devin accepts normal
	// (alias auto), accept-edits, smart, dangerous (aliases yolo, bypass) and
	// autonomous (which requires --sandbox).
	PermissionMode string

	// ExtraEnv is appended to the subprocess environment; useful for test
	// markers or sandbox hooks.
	ExtraEnv []string

	// Timeout caps each subprocess invocation. Zero means no timeout.
	Timeout time.Duration
}

// New returns a Provider that resolves `devin` via PATH.
func New() *Provider { return &Provider{} }

// NewWithBinary returns a Provider pinned to a specific binary path; useful
// for tests that ship a fake devin binary in a tempdir.
func NewWithBinary(path string) *Provider {
	return &Provider{BinaryPath: path}
}

// Name satisfies run_flow.Provider.
func (p *Provider) Name() string { return ProviderName }

// ReadsWorkspace satisfies run_flow.WorkspaceReader: Devin runs with the
// project at hand and can read its files.
func (p *Provider) ReadsWorkspace() bool { return true }

// Complete runs `devin -p` with the supplied prompt and returns the text the
// CLI printed. Devin's print mode does not document structured usage, so
// tokens and cost are reported as not measured (plan D3).
func (p *Provider) Complete(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	bin, err := p.resolveBinary()
	if err != nil {
		return run_flow.ProviderResponse{}, err
	}

	prompt := req.Prompt
	if req.Lens != "" {
		prompt = textutil.WrapLensPrompt(req.Lens, prompt)
	}

	materialized, err := materializeCapabilities(req.WorkspaceDir, req.CapabilityRecords)
	if err != nil {
		return run_flow.ProviderResponse{}, err
	}
	defer func() { _ = materialized.Cleanup() }()

	sessionID := strings.TrimSpace(req.SessionID)

	args := make([]string, 0, 11)
	args = append(args, materialized.Args...)
	if model := normalizeModel(req.Model); model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, sessionArgs(sessionID)...)
	args = append(args,
		"--permission-mode", p.permissionMode(),
		"--respect-workspace-trust", "false",
		"-p", "--", prompt,
	)

	res, err := cliexec.Run(ctx, cliexec.Spec{
		Bin:        bin,
		Args:       args,
		Env:        p.ExtraEnv,
		Dir:        req.WorkspaceDir,
		Timeout:    p.Timeout,
		LiveWriter: req.LiveWriter,
	})
	if err != nil {
		if runErr, ok := err.(*cliexec.RunError); ok {
			if runErr.Kind == cliexec.KindTimeout {
				return run_flow.ProviderResponse{}, fmt.Errorf("devin: timeout after %s", p.Timeout)
			}
			if runErr.Kind == cliexec.KindCanceled {
				return run_flow.ProviderResponse{}, fmt.Errorf("devin: execution canceled: %w", runErr.Err)
			}
			// A rate limit is never raised from here: the CLI reports
			// failures as free text plus an exit status, with no HTTP
			// code to prove a 429. The error stays ambiguous and the
			// harness does not retry it on a guess (S8).
			return run_flow.ProviderResponse{}, fmt.Errorf("devin: %w (stderr=%q, stdout=%q)",
				runErr.Err, strings.TrimSpace(runErr.Stderr), strings.TrimSpace(runErr.Stdout))
		}
		return run_flow.ProviderResponse{}, err
	}

	if strings.TrimSpace(res.Stdout) == "" && strings.TrimSpace(res.Stderr) != "" {
		return run_flow.ProviderResponse{}, fmt.Errorf("devin: execution produced no output: %s", strings.TrimSpace(res.Stderr))
	}

	findings, findingsParseError := parseFindings(req, res.Stdout)
	resp := run_flow.ProviderResponse{
		Output:             res.Stdout,
		TokensIn:           0,
		TokensOut:          0,
		CostUSD:            0,
		TokensInMeasured:   ptr(false),
		TokensOutMeasured:  ptr(false),
		CostMeasured:       ptr(false),
		Findings:           findings,
		FindingsParseError: findingsParseError,
		DurationMs:         res.Duration.Milliseconds(),
	}
	resp.SessionID, resp.SessionResumed = sessionOf(sessionID)
	return resp, nil
}

// CountChangedLines satisfies run_flow.Provider.
func (p *Provider) CountChangedLines(prev, curr string) int {
	return textutil.CountChangedLines(prev, curr)
}

// ResolveBinary returns the absolute path of the devin binary the provider
// would run, or an error when there is none.
func (p *Provider) ResolveBinary() (string, error) { return p.resolveBinary() }

func (p *Provider) resolveBinary() (string, error) {
	if p.BinaryPath != "" {
		if _, err := os.Stat(p.BinaryPath); err != nil {
			return "", fmt.Errorf("devin: pinned binary %q: %w", p.BinaryPath, err)
		}
		return p.BinaryPath, nil
	}
	path, err := cliexec.ResolveBinary(p.BinaryPath, ProviderName)
	if err != nil {
		return "", fmt.Errorf("devin: binary not found in PATH (install Devin CLI or pin BinaryPath): %w", err)
	}
	abs, _ := filepath.Abs(path)
	return abs, nil
}

func (p *Provider) permissionMode() string {
	if mode := strings.TrimSpace(p.PermissionMode); mode != "" {
		return mode
	}
	return DefaultPermissionMode
}

// normalizeModel turns a catalog id (devin/swe-2) into the name the CLI
// receives (swe-2). An empty model means "let Devin use its default".
func normalizeModel(model string) string {
	m := strings.TrimSpace(model)
	m = strings.TrimPrefix(m, ProviderName+"/")
	return strings.TrimSpace(m)
}

func parseFindings(req run_flow.ProviderRequest, output string) ([]orchestration.Finding, string) {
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

// ptr returns a pointer to the given value.
func ptr[V any](v V) *V { return &v }
