// Package antigravity implements the provider.Provider adapter for the
// Antigravity CLI (agy).
package antigravity

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/provider"
	"github.com/yan2005dris-afk/pandorx/internal/provider/cliexec"
	"github.com/yan2005dris-afk/pandorx/internal/provider/textutil"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

const ProviderName = "antigravity"

// Provider implements provider.Provider against the Antigravity CLI.
type Provider struct {
	BinaryPath string
	ExtraEnv   []string
	Timeout    time.Duration
}

func New() *Provider { return &Provider{} }

func NewWithBinary(path string) *Provider { return &Provider{BinaryPath: path} }

func (p *Provider) Name() string { return ProviderName }

func (p *Provider) ReadsWorkspace() bool { return true }

// Complete runs agy with its stream-json input/output protocol and extracts
// the response, session identifier and provider-reported token usage. The
// response text is passed to the lens-finding parser; token metrics carry
// measurement provenance so "measured 0" differs from "not measured".
func (p *Provider) Complete(ctx context.Context, req provider.ProviderRequest) (provider.ProviderResponse, error) {
	stdin, args, mat, err := p.prepare(req)
	if err != nil {
		return provider.ProviderResponse{}, err
	}
	defer func() { _ = mat.Cleanup() }()

	var live *liveWriter
	var liveOutput io.Writer
	if req.LiveWriter != nil {
		live = newLiveWriter(req.LiveWriter)
		liveOutput = live
	}
	if live != nil {
		defer func() { _ = live.Flush() }()
	}
	res, err := p.run(ctx, req, stdin, args, liveOutput)
	if err != nil {
		return provider.ProviderResponse{}, err
	}
	return projectResponse(req, res)
}

var _ provider.StreamingProvider = (*Provider)(nil)

// CompleteStream runs agy exactly like Complete and hands every text delta of
// the answer to onDelta while the CLI is still writing. The final response is
// projected from the same captured output Complete reads, so a CLI that does
// not emit step_update events still answers the turn (without deltas) instead
// of failing it. A rejected delta cancels the run and surfaces as its error;
// a timeout or cancellation of the caller propagates.
func (p *Provider) CompleteStream(ctx context.Context, req provider.ProviderRequest, onDelta func(string) error) (provider.ProviderResponse, error) {
	if onDelta == nil {
		return p.Complete(ctx, req)
	}
	stdin, args, mat, err := p.prepare(req)
	if err != nil {
		return provider.ProviderResponse{}, err
	}
	defer func() { _ = mat.Cleanup() }()

	// The delta writer cancels the run when the consumer rejects a fragment.
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stream := newDeltaWriter(onDelta, cancel)

	res, runErr := p.run(runCtx, req, stdin, args, stream)
	stream.Finish()
	if deltaErr := stream.DeltaError(); deltaErr != nil {
		return provider.ProviderResponse{}, deltaErr
	}
	if runErr != nil {
		if ctx.Err() != nil {
			return provider.ProviderResponse{}, ctx.Err()
		}
		return provider.ProviderResponse{}, runErr
	}
	return projectResponse(req, res)
}

// prepare renders one turn into the pieces the agy invocation needs: the
// stdin message, the arguments and the ephemeral settings file.
func (p *Provider) prepare(req provider.ProviderRequest) (string, []string, materializedSettings, error) {
	prompt := conversationPrompt(req)
	if req.Lens != "" {
		prompt = textutil.WrapLensPrompt(req.Lens, prompt)
	}
	stdin, err := encodePrompt(prompt)
	if err != nil {
		return "", nil, materializedSettings{}, fmt.Errorf("antigravity: encode prompt: %w", err)
	}

	mat, err := materializeSettings(req.WorkspaceDir, req)
	if err != nil {
		return "", nil, materializedSettings{}, err
	}

	args := []string{
		"--print=",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--model", req.Model,
		"--settings", mat.Path,
	}
	if req.SessionID != "" {
		args = append(args, "--conversation", req.SessionID)
	}
	return stdin, args, mat, nil
}

// run executes agy and maps its failures: a timeout names the configured
// deadline and any other failure carries both captured streams.
func (p *Provider) run(ctx context.Context, req provider.ProviderRequest, stdin string, args []string, live io.Writer) (cliexec.Result, error) {
	bin, err := p.resolveBinary()
	if err != nil {
		return cliexec.Result{}, err
	}
	res, err := cliexec.Run(ctx, cliexec.Spec{
		Bin:        bin,
		Args:       args,
		Stdin:      stdin,
		Env:        p.ExtraEnv,
		Dir:        req.WorkspaceDir,
		Timeout:    p.Timeout,
		LiveWriter: live,
	})
	if err != nil {
		if runErr, ok := err.(*cliexec.RunError); ok {
			if runErr.Kind == cliexec.KindTimeout {
				return cliexec.Result{}, fmt.Errorf("antigravity: timeout after %s", p.Timeout)
			}
			return cliexec.Result{}, fmt.Errorf("antigravity: %w (stderr=%q, stdout=%q)", runErr.Err,
				strings.TrimSpace(runErr.Stderr), strings.TrimSpace(runErr.Stdout))
		}
		return cliexec.Result{}, err
	}
	return res, nil
}

// projectResponse turns the captured output into the provider response: the
// one projection Complete and CompleteStream share.
func projectResponse(req provider.ProviderRequest, res cliexec.Result) (provider.ProviderResponse, error) {
	output := res.Stdout

	// Check for the error case: if stdout is empty and stderr contains
	// diagnostics, return an error (preserving existing behavior for
	// headless permission denial and similar issues). This check happens
	// before JSON parsing so that stderr diagnostics are not lost.
	trimmedStdout := strings.TrimSpace(output)
	trimmedStderr := strings.TrimSpace(res.Stderr)
	if len(trimmedStdout) == 0 && len(trimmedStderr) > 0 {
		return provider.ProviderResponse{}, fmt.Errorf("antigravity: execution produced no output: %s", trimmedStderr)
	}

	jsonResp, structured, parseErr := parseResult(output)
	if parseErr != nil {
		return provider.ProviderResponse{}, parseErr
	}
	if jsonResp != nil {
		if jsonResp.Status != "SUCCESS" {
			return provider.ProviderResponse{}, fmt.Errorf("antigravity: run ended with status %q", jsonResp.Status)
		}
		if jsonResp.Response == nil {
			return provider.ProviderResponse{}, fmt.Errorf("antigravity: successful result omitted response")
		}
		if strings.TrimSpace(*jsonResp.Response) == "" {
			return provider.ProviderResponse{}, fmt.Errorf("antigravity: successful result returned an empty response")
		}
		inTokens, outTokens := 0, 0
		measuredIn, measuredOut := false, false
		if jsonResp.Usage.InputTokens != nil {
			inTokens, measuredIn = *jsonResp.Usage.InputTokens, true
		}
		if jsonResp.Usage.OutputTokens != nil {
			outTokens, measuredOut = *jsonResp.Usage.OutputTokens, true
		}

		// Parse findings from the unwrapped response text
		var findings []orchestration.Finding
		var findingsParseError string
		if len(req.Lenses) > 0 {
			parsed, parseErr := textutil.ParseFindingsForLenses(req.Lenses, *jsonResp.Response)
			if parseErr != nil {
				findingsParseError = parseErr.Error()
			} else {
				findings = parsed
			}
		} else if req.Lens != "" {
			parsed, parseErr := textutil.ParseFindings(req.Lens, *jsonResp.Response)
			if parseErr != nil {
				findingsParseError = parseErr.Error()
			} else {
				findings = parsed
			}
		}

		sessionID := jsonResp.ConversationID
		if sessionID == "" {
			sessionID = req.SessionID
		}
		return provider.ProviderResponse{
			Output:             *jsonResp.Response,
			TokensIn:           inTokens,
			TokensOut:          outTokens,
			CostUSD:            0, // Antigravity does not report cost
			TokensInMeasured:   ptr(measuredIn),
			TokensOutMeasured:  ptr(measuredOut),
			CostMeasured:       ptr(false), // cost not reported by agy
			Findings:           findings,
			FindingsParseError: findingsParseError,
			DurationMs:         res.Duration.Milliseconds(),
			SessionID:          sessionID,
			SessionResumed:     req.SessionID != "",
		}, nil
	}
	if structured {
		return provider.ProviderResponse{}, fmt.Errorf("antigravity: structured output did not contain a result")
	}

	// Fallback: if JSON parsing fails, treat stdout as plain text
	// and parse findings from it (preserving existing behavior)
	output = res.Stdout
	var findings []orchestration.Finding
	var findingsParseError string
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

	return provider.ProviderResponse{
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
		SessionID:          "",
		SessionResumed:     false,
	}, nil
}

func (p *Provider) CountChangedLines(prev, curr string) int {
	return textutil.CountChangedLines(prev, curr)
}

func (p *Provider) resolveBinary() (string, error) {
	if p.BinaryPath != "" {
		if _, err := os.Stat(p.BinaryPath); err != nil {
			return "", fmt.Errorf("antigravity: pinned binary %q: %w", p.BinaryPath, err)
		}
		return p.BinaryPath, nil
	}
	path, err := cliexec.ResolveBinary(p.BinaryPath, "agy")
	if err != nil {
		return "", fmt.Errorf("antigravity: binary not found in PATH (install agy or pin BinaryPath): %w", err)
	}
	abs, _ := filepath.Abs(path)
	return abs, nil
}

// ptr returns a pointer to the given value.
func ptr[V any](v V) *V { return &v }

var _ provider.Provider = (*Provider)(nil)
