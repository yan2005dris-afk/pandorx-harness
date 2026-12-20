package run_flow_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/state"
)

// budgetUnitFlow is a one-lens flow: orchestrator, implementer, reviewer.
const budgetUnitFlow = `
name: budget-unit-flow
providers:
  - name: a
    provider: claude
    model: opus-4
  - name: b
    provider: claude
    model: sonnet-4
  - name: c
    provider: claude
    model: haiku-4
steps:
  - name: plan
    role: orchestrator
    provider_ref: a
    prompt_template: "Plan for: {{task}}"
  - name: code
    role: implementer
    provider_ref: b
    prompt_template: "Implement: {{previous_output}}"
  - name: review
    role: reviewer
    provider_ref: c
    prompt_template: "Review lens {{lens}}: {{previous_output}}"
    lenses:
      - specs-contract
`

// budgetUnitProvider returns a fixed response per call and reports a fixed
// number of changed lines for every correction.
type budgetUnitProvider struct {
	name        string
	mu          sync.Mutex
	resp        []run_flow.ProviderResponse
	findings    [][]orchestration.Finding
	calls       int
	changedLine int
}

func (p *budgetUnitProvider) Name() string { return p.name }

func (p *budgetUnitProvider) Complete(_ context.Context, _ run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.calls >= len(p.resp) {
		return run_flow.ProviderResponse{Output: "", StopReason: "no scripted response"}, nil
	}
	r := p.resp[p.calls]
	if p.calls < len(p.findings) {
		r.Findings = p.findings[p.calls]
	}
	p.calls++
	return r, nil
}

// CountChangedLines reports the number of changed lines the probe declares.
// The engine compares this running total against the budget, so the number of
// corrections the engine allows is the proof of the unit of the budget.
func (p *budgetUnitProvider) CountChangedLines(prev, curr string) int {
	if prev == "" || curr == "" || prev == curr {
		return 0
	}
	return p.changedLine
}

type budgetUnitSink struct {
	mu       sync.Mutex
	lineages map[string]*orchestration.Lineage
}

func (s *budgetUnitSink) Save(_ context.Context, l *orchestration.Lineage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lineages[l.ID] = l
	return nil
}

func (s *budgetUnitSink) Load(_ context.Context, id string) (*orchestration.Lineage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.lineages[id]
	if !ok {
		return nil, fmt.Errorf("no lineage %q", id)
	}
	return l, nil
}

func budgetUnitFinding(t *testing.T, claim string) orchestration.Finding {
	t.Helper()
	id, err := orchestration.NewFindingID()
	if err != nil {
		t.Fatalf("NewFindingID: %v", err)
	}
	return orchestration.Finding{ID: id, Location: "x.go:1", Severity: orchestration.SeverityMajor, Claim: claim}
}

// runBudgetUnitFlow runs the one-lens flow with a budget and a provider that
// reports `changed` changed lines per correction, and returns the terminal
// state, the accumulated changed lines and the number of corrections.
func runBudgetUnitFlow(t *testing.T, budget, changed int) (state.State, int, int) {
	t.Helper()
	spec, err := orchestration.ParseFlowSpec([]byte(budgetUnitFlow))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	pA := &budgetUnitProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "the plan", DurationMs: 1}}}
	impl := make([]run_flow.ProviderResponse, 0, 12)
	reviewer := make([]run_flow.ProviderResponse, 0, 12)
	reviewFindings := make([][]orchestration.Finding, 0, 12)
	for i := 0; i < 12; i++ {
		impl = append(impl, run_flow.ProviderResponse{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\n" + fmt.Sprintf("the code v%d", i), DurationMs: 1})
		reviewer = append(reviewer, run_flow.ProviderResponse{Output: "lens output", DurationMs: 1})
		reviewFindings = append(reviewFindings, []orchestration.Finding{budgetUnitFinding(t, "still broken")})
	}
	pB := &budgetUnitProvider{name: "b", resp: impl, changedLine: changed}
	pC := &budgetUnitProvider{name: "c", resp: reviewer, findings: reviewFindings}

	sink := &budgetUnitSink{lineages: map[string]*orchestration.Lineage{}}
	svc := run_flow.NewService()
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers:             []run_flow.Provider{pA, pB, pC},
		Sink:                  sink,
		CorrectionBudgetLines: budget,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return res.TerminalState, res.Lineage.CorrectionChangedLines, res.Lineage.CorrectionAttempts
}

// TestTheProbeTheBudgetOfTheEngineIsCountedInChangedLines covers the unit of
// the cap: the engine bounds the correction cycle with changed lines. A
// budget of 7 with a provider that reports 7 changed lines per correction
// allows exactly one correction and then escalates.
func TestTheProbeTheBudgetOfTheEngineIsCountedInChangedLines(t *testing.T) {
	terminal, changed, attempts := runBudgetUnitFlow(t, 7, 7)
	if terminal != state.StateEscalated {
		t.Fatalf("terminal = %q, want escalated", terminal)
	}
	if changed != 7 {
		t.Errorf("changed lines = %d, want 7", changed)
	}
	if attempts != 1 {
		t.Errorf("correction attempts = %d, want 1", attempts)
	}
}

// TestTheProbeTheBudgetOfTheEngineIsNotCountedInRounds covers the same unit
// from the other side: a budget of 13 with 7 changed lines per correction
// allows two corrections, because the running total reaches 14. A budget
// counted in rounds would have allowed thirteen.
func TestTheProbeTheBudgetOfTheEngineIsNotCountedInRounds(t *testing.T) {
	terminal, changed, attempts := runBudgetUnitFlow(t, 13, 7)
	if terminal != state.StateEscalated {
		t.Fatalf("terminal = %q, want escalated", terminal)
	}
	if changed != 14 {
		t.Errorf("changed lines = %d, want 14", changed)
	}
	if attempts != 2 {
		t.Errorf("correction attempts = %d, want 2", attempts)
	}
}

// TestTheProbeTheDefaultOfTheEngineIsTwoHundredChangedLines covers the
// default: with 100 changed lines per correction the flow escalates after
// two corrections, because the default is 200 changed lines.
func TestTheProbeTheDefaultOfTheEngineIsTwoHundredChangedLines(t *testing.T) {
	terminal, changed, attempts := runBudgetUnitFlow(t, 0, 100)
	if terminal != state.StateEscalated {
		t.Fatalf("terminal = %q, want escalated", terminal)
	}
	if changed != 200 {
		t.Errorf("changed lines = %d, want 200", changed)
	}
	if attempts != 2 {
		t.Errorf("correction attempts = %d, want 2", attempts)
	}
}
