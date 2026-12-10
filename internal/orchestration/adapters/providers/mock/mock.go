// Package mock provides a deterministic Provider for development, demos,
// and tests. It is NOT a real coding-agent adapter; production adapters
// live under providers/claude, providers/antigravity, etc.
//
// The mock is selected when no real provider is configured for a
// ProviderRef, or when the flow specifies provider: "mock". This makes
// `pandorx run --flow=...` work out of the box on a fresh install
// without requiring Claude Code or Antigravity to be installed.
package mock

import (
	"context"
	"fmt"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"strings"
	"sync"
)

// Provider is the deterministic mock. It supports a configurable response
// per role, plus an optional hook the caller can use to inject findings.
var _ run_flow.Provider = (*Provider)(nil)
var _ run_flow.WorkspaceReader = (*Provider)(nil)

type Provider struct {
	mu sync.Mutex

	// ReadsWorkspaceFlag controls what ReadsWorkspace reports. Defaults to true.
	ReadsWorkspaceFlag *bool

	// OrchestratorResponse is returned for orchestrator steps.
	OrchestratorResponse string

	// ImplementerResponse is returned for implementer steps.
	ImplementerResponse string

	// ImplementerCorrectionResponse is returned for implementer steps
	// when the caller is exercising a a correction cycle.
	ImplementerCorrectionResponse string

	// LensResponses maps Lens -> response string. Defaults to a friendly
	// message per lens when the map is missing the key.
	LensResponses map[orchestration.Lens]string

	// LensFindings, when set, replaces the parsed Findings for the
	// matching lens. Use to seed the mock with synthetic findings.
	LensFindings map[orchestration.Lens][]orchestration.Finding

	// TokensIn/TokensOut/CostUSD are reported for every call.
	TokensIn  int
	TokensOut int
	CostUSD   float64

	// ChangedLines is the CountChangedLines return value when prev != curr.
	ChangedLines int

	// SessionID is the server-side session the mock opens when the request
	// carries none. Empty means the mock declares no session: the answer
	// comes back without a session id and the harness falls back to the
	// history.
	SessionID string

	// LastSessionID is the session id the mock received in the last call.
	// Tests assert on it to prove the harness reused one session.
	LastSessionID string

	// LastHistory is the history the mock received in the last call.
	LastHistory []run_flow.Turn
}

// New returns a Provider preconfigured with friendly defaults.
func New() *Provider {
	return &Provider{
		OrchestratorResponse: "1. analyze the request\n2. implement the change\n3. verify with tests",
		ImplementerResponse:  "diff --git a/x.go b/x.go\n+func Foo() { /* ... */ }",
		LensResponses: map[orchestration.Lens]string{
			orchestration.LensSpecsContract:         "all specs and contracts verified",
			orchestration.LensReuseCohesion:         "components reused, high cohesion",
			orchestration.LensComplexityClarity:     "functions are concise and clear",
			orchestration.LensSecurityResilience:    "validation strict and fail-closed",
			orchestration.LensAdversarialInvariants: "invariants and boundary conditions hold",
		},
		TokensIn:  10,
		TokensOut: 20,
		CostUSD:   0.001,
	}
}

// Name satisfies run_flow.Provider.
// ReadsWorkspace satisfies run_flow.WorkspaceReader.
func (p *Provider) ReadsWorkspace() bool {
	if p.ReadsWorkspaceFlag != nil {
		return *p.ReadsWorkspaceFlag
	}
	return true
}

func (p *Provider) Name() string { return "mock" }

// Complete returns the response matching the call's role. For lens calls
// the response varies by lens.
//
// The mock records the session and the history it was given, and answers
// with the session it used: the one it was handed (resumed), or the one it
// opens when the request carries none.
func (p *Provider) Complete(_ context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.LastSessionID = req.SessionID
	p.LastHistory = append([]run_flow.Turn(nil), req.History...)

	out := p.responseFor(req)
	resp := run_flow.ProviderResponse{
		Output:     out,
		TokensIn:   p.TokensIn,
		TokensOut:  p.TokensOut,
		CostUSD:    p.CostUSD,
		DurationMs: 5,
		SessionID:  p.sessionFor(req),
	}
	if req.SessionID != "" {
		resp.SessionResumed = true
	}
	if len(req.Lenses) > 0 {
		// A consolidated pass covers several lenses in one call: the
		// findings of every lens of the pass belong to that answer.
		for _, lens := range req.Lenses {
			resp.Findings = append(resp.Findings, p.findingsFor(lens)...)
		}
	} else {
		resp.Findings = p.findingsFor(req.Lens)
	}
	return resp, nil
}

// findingsFor returns a copy of the findings the mock holds for a lens, so
// the caller cannot mutate the map's slice.
func (p *Provider) findingsFor(lens orchestration.Lens) []orchestration.Finding {
	findings, ok := p.LensFindings[lens]
	if !ok {
		return nil
	}
	clone := make([]orchestration.Finding, len(findings))
	copy(clone, findings)
	return clone
}

// sessionFor picks the session the answer reports: the one the request
// resumed, or the one the mock opens when the request carries none.
func (p *Provider) sessionFor(req run_flow.ProviderRequest) string {
	if req.SessionID != "" {
		return req.SessionID
	}
	return p.SessionID
}

// responseFor picks the canned response that matches the call shape.
func (p *Provider) responseFor(req run_flow.ProviderRequest) string {
	switch {
	case len(req.Lenses) > 0:
		// A consolidated pass covers several lenses in one call.
		return fmt.Sprintf("mock consolidated review of %d lenses", len(req.Lenses))
	case req.Lens != "":
		if r, ok := p.LensResponses[req.Lens]; ok {
			return r
		}
		return fmt.Sprintf("mock lens %s: no findings", req.Lens)
	case strings.Contains(req.Prompt, "Implement:"):
		if p.ImplementerCorrectionResponse != "" {
			return p.ImplementerCorrectionResponse
		}
		return p.ImplementerResponse
	case strings.Contains(req.Prompt, "Plan"):
		return p.OrchestratorResponse
	default:
		return p.ImplementerResponse
	}
}

// CountChangedLines satisfies run_flow.Provider. Returns p.ChangedLines
// when prev and curr differ, 0 when they are equal.
func (p *Provider) CountChangedLines(prev, curr string) int {
	if prev == curr {
		return 0
	}
	return p.ChangedLines
}
