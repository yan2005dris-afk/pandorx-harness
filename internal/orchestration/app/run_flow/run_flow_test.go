package run_flow_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// scriptedProvider returns a fixed response per call. The resp slice is
// consumed sequentially. The Provider also implements CountChangedLines by
// counting non-empty new lines, which keeps the correction budget logic
// observable in tests.
type scriptedProvider struct {
	name             string
	mu               sync.Mutex
	resp             []run_flow.ProviderResponse
	findings         [][]orchestration.Finding // optional per-call findings
	calls            int
	changedLinesHint int // used when CountChangedLines is called with empty prev/curr
	requests         []run_flow.ProviderRequest
	readsWorkspace   *bool
	capabilities     *run_flow.ProviderCapabilitySet
}

// ProviderCapabilities declares a session by default: the scripted fake
// accepts and echoes the id it is given. A test that needs an adapter without
// the behavior sets capabilities to the zero set.
func (p *scriptedProvider) ProviderCapabilities() run_flow.ProviderCapabilitySet {
	if p.capabilities != nil {
		return *p.capabilities
	}
	return run_flow.ProviderCapabilitySet{SessionContinuity: true}
}

func (p *scriptedProvider) ReadsWorkspace() bool {
	if p.readsWorkspace != nil {
		return *p.readsWorkspace
	}
	return true
}

func (p *scriptedProvider) CallCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

// findingWithoutLens creates a Finding with the Lens field left empty so
// the Service's normalize step can tag it with the lens that was actually
// run. Tests that want to assert a mismatch should set Lens explicitly.
func findingWithoutLens(t *testing.T, location string, sev orchestration.Severity, claim string) orchestration.Finding {
	t.Helper()
	id, err := orchestration.NewFindingID()
	if err != nil {
		t.Fatalf("NewFindingID: %v", err)
	}
	return orchestration.Finding{
		ID:       id,
		Location: location,
		Severity: sev,
		Claim:    claim,
	}
}

func (p *scriptedProvider) Name() string { return p.name }

func (p *scriptedProvider) Complete(_ context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, req)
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

func (p *scriptedProvider) CountChangedLines(prev, curr string) int {
	if prev == "" {
		return p.changedLinesHint
	}
	if curr == "" {
		return 0
	}
	if prev == curr {
		return 0
	}
	if p.changedLinesHint > 0 {
		return p.changedLinesHint
	}
	// Default: count lines that differ. Use a simple line-set heuristic
	// that is good enough for tests: count the absolute difference in
	// newline counts, floor 1 if there is any change at all.
	pc := strings.Count(prev, "\n")
	cc := strings.Count(curr, "\n")
	diff := pc - cc
	if diff < 0 {
		diff = -diff
	}
	if diff == 0 {
		return 1
	}
	return diff
}

// memorySink is an in-memory LineageSink for tests.
type memorySink struct {
	mu       sync.Mutex
	lineages map[string]*orchestration.Lineage
}

func newMemorySink() *memorySink {
	return &memorySink{lineages: map[string]*orchestration.Lineage{}}
}

func (m *memorySink) Save(_ context.Context, l *orchestration.Lineage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lineages[l.ID] = l
	return nil
}

func (m *memorySink) Load(_ context.Context, id string) (*orchestration.Lineage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.lineages[id]
	if !ok {
		return nil, nil
	}
	return l, nil
}

const flowYAML = `
name: t-flow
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
      - reuse-cohesion
      - complexity-clarity
      - security-resilience
`

func TestRunFlowHappyPathAllLensesPass(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	// orchestrator, implementer, 4 lens — 6 responses total, all with empty findings.
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nthe code", DurationMs: 10},
	}}
	empty := run_flow.ProviderResponse{Output: "lens output", DurationMs: 10}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		empty, empty, empty, empty,
	}}

	sink := newMemorySink()
	svc := run_flow.NewService()
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB, pC}, Sink: sink,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal = %q want approved", res.TerminalState)
	}
	if res.Receipt.Schema != orchestration.SchemaReceipt {
		t.Fatalf("receipt schema = %q", res.Receipt.Schema)
	}
	if err := res.Receipt.Validate(); err != nil {
		t.Fatalf("Receipt.Validate: %v", err)
	}
	if res.StepsExecuted != 6 {
		t.Fatalf("steps executed = %d want 6 (orch+impl+4 lens)", res.StepsExecuted)
	}
	if got := pB.requests[0].ContextPackage; !got.MatchesPrompt(pB.requests[0].Prompt) {
		t.Fatalf("implementer request did not carry its frozen package")
	}
	if len(res.Receipt.SelectedLenses) != 4 {
		t.Fatalf("selected lenses = %d want 4", len(res.Receipt.SelectedLenses))
	}
	if res.Receipt.RiskLevel != orchestration.RiskLevelLow {
		t.Fatalf("risk level = %q want low", res.Receipt.RiskLevel)
	}
}

func TestRunFlowCriticalFindingEscalates(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatal(err)
	}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "plan", DurationMs: 10},
	}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\ncode", DurationMs: 10},
	}}
	empty := run_flow.ProviderResponse{Output: "lens output", DurationMs: 10}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		empty, empty, empty, empty,
	}}
	pC.findings = [][]orchestration.Finding{
		// specs-contract lens: one critical finding (no Lens set so the
		// service can tag it with the actual lens that ran)
		{
			findingWithoutLens(t, "x.go:1", orchestration.SeverityCritical, "rm -rf executed"),
		},
		nil, nil, nil,
	}

	sink := newMemorySink()
	svc := run_flow.NewService()
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB, pC}, Sink: sink,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.TerminalState != sdomain.StateEscalated {
		t.Fatalf("terminal = %q want escalated", res.TerminalState)
	}
	if res.Receipt.RiskLevel != orchestration.RiskLevelCritical {
		t.Fatalf("risk = %q want critical", res.Receipt.RiskLevel)
	}
}

func TestRunFlowRequiredInconclusiveGateEscalates(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatal(err)
	}
	spec.Steps[2].Lenses = []string{"specs-contract"}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "plan", DurationMs: 10},
	}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- S1 | go test ./... | passed | exit 0, PASS\n- S1 | required | CI test | inconclusive | failed before steps, logs unavailable | https://example.com/jobs/1", DurationMs: 10},
	}}
	empty := run_flow.ProviderResponse{Output: "lens output", DurationMs: 10}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		empty,
	}}
	blocker := findingWithoutLens(t, "apply.md:8", orchestration.SeverityCritical,
		"Required CI gate inconclusive. Rerun CI or request a human decision.")
	blocker.Evidence = "CI test failed before any steps and logs are unavailable: https://example.com/jobs/1"
	pC.findings = [][]orchestration.Finding{{blocker}}

	sink := newMemorySink()
	svc := run_flow.NewService()
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB, pC}, Sink: sink,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.TerminalState != sdomain.StateEscalated {
		t.Fatalf("terminal = %q want escalated", res.TerminalState)
	}
	if len(pB.requests) != 1 {
		t.Fatalf("expected one implementer call and no code correction, got %d", len(pB.requests))
	}
	if prompt := pC.requests[0].Prompt; !strings.Contains(prompt, "Plan under review:") ||
		!strings.Contains(prompt, "rerun or human decision") {
		t.Fatalf("review prompt lacks the plan or the evidence policy:\n%s", prompt)
	}
	findings := res.Lineage.LensResultsList()[0].Findings
	if len(findings) != 1 || findings[0].Evidence != blocker.Evidence {
		t.Fatalf("review did not preserve the gate evidence: %+v", findings)
	}
}

func TestRunFlowMajorFindingTriggersCorrection(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatal(err)
	}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "plan", DurationMs: 10},
	}}
	// implementer: first attempt, then correction
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nfirst attempt", DurationMs: 10},
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\ncorrected attempt", DurationMs: 10},
	}}
	empty := run_flow.ProviderResponse{Output: "lens output", DurationMs: 10}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		empty, empty, empty, empty, // initial 4 lens
		empty, empty, empty, empty, // re-review 4 lens
	}}
	pC.findings = [][]orchestration.Finding{
		// initial: one major finding on specs-contract
		{findingWithoutLens(t, "x.go:1", orchestration.SeverityMajor, "missing nil check")},
		nil, nil, nil,
		// re-review: empty (all clear)
		nil, nil, nil, nil,
	}

	sink := newMemorySink()
	svc := run_flow.NewService()
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB, pC}, Sink: sink,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal = %q want approved (correction resolved)", res.TerminalState)
	}
	if res.Receipt.CorrectionAttempts != 1 {
		t.Fatalf("CorrectionAttempts = %d want 1", res.Receipt.CorrectionAttempts)
	}
	if res.Receipt.ChangedLines < 1 {
		t.Fatalf("ChangedLines = %d want >0", res.Receipt.ChangedLines)
	}
}

func TestRunFlowBudgetExhaustionEscalates(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatal(err)
	}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "plan", DurationMs: 10},
	}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nv1", DurationMs: 10},
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nv2", DurationMs: 10},
	}}
	empty := run_flow.ProviderResponse{Output: "lens output", DurationMs: 10}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		empty, empty, empty, empty,
		empty, empty, empty, empty,
	}}
	pC.findings = [][]orchestration.Finding{
		// initial: major finding
		{findingWithoutLens(t, "x.go:1", orchestration.SeverityMajor, "missing nil check")},
		nil, nil, nil,
		// re-review: still has findings (major)
		{findingWithoutLens(t, "x.go:1", orchestration.SeverityMajor, "still missing")},
		nil, nil, nil,
		// second re-review would only happen if budget allows, but the
		// budget here is 10 so the budget check should escalate before
		// any more reviews. We provide extra responses defensively.
		nil, nil, nil, nil,
	}
	// hint that the correction is large; we cap budget to something tiny so
	// the correction is rejected on budget grounds before re-review is even
	// fully consumed.
	pB.changedLinesHint = 1000

	sink := newMemorySink()
	svc := run_flow.NewService()
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers:             []run_flow.Provider{pA, pB, pC},
		Sink:                  sink,
		CorrectionBudgetLines: 10,
	})
	if err != nil {
		t.Fatalf("Run: %v (pC.calls=%d)", err, pC.CallCount())
	}
	if res.TerminalState != sdomain.StateEscalated {
		t.Fatalf("terminal = %q want escalated (pC.calls=%d)", res.TerminalState, pC.CallCount())
	}
}

func TestRunFlowRejectsMissingProviderRef(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatal(err)
	}
	// Register only a/b; reviewer (c) is missing.
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "x"}}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\ny"}}}

	sink := newMemorySink()
	svc := run_flow.NewService()
	_, err = svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB}, Sink: sink,
	})
	if err == nil || !strings.Contains(err.Error(), "not registered") {
		t.Fatalf("expected missing-provider error, got %v", err)
	}
}

func TestRunFlowReceiptUsesPandorxSchema(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatal(err)
	}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "plan"}}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\ncode"}}}
	empty := run_flow.ProviderResponse{Output: "lens ok"}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{empty, empty, empty, empty}}

	sink := newMemorySink()
	svc := run_flow.NewService()
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB, pC}, Sink: sink,
	})
	if err != nil {
		t.Fatal(err)
	}
	r := res.Receipt
	if r.Schema != orchestration.SchemaReceipt {
		t.Fatalf("schema = %q want %q", r.Schema, orchestration.SchemaReceipt)
	}
	if r.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal_state = %q", r.TerminalState)
	}
	if r.PathsDigest == "" || !strings.HasPrefix(r.PathsDigest, "sha256:") {
		t.Fatalf("paths_digest malformed: %q", r.PathsDigest)
	}
	if r.LedgerHash == "" || !strings.HasPrefix(r.LedgerHash, "sha256:") {
		t.Fatalf("ledger_hash malformed: %q", r.LedgerHash)
	}
	if r.EvidenceHash == "" || !strings.HasPrefix(r.EvidenceHash, "sha256:") {
		t.Fatalf("evidence_hash malformed: %q", r.EvidenceHash)
	}
}

// e2ePDDFlowYAML declares orchestrator → planner → implementer → reviewer
// with mock providers, so a full PDD pass can be exercised end to end
// without external credentials.
const e2ePDDFlowYAML = `
name: e2e-pdd-flow
providers:
  - name: orch
    provider: mock
    model: opus-4
  - name: plan
    provider: mock
    model: sonnet-4
  - name: code
    provider: mock
    model: haiku-4
  - name: review
    provider: mock
    model: haiku-4
steps:
  - name: coordinate
    role: orchestrator
    provider_ref: orch
    prompt_template: "Plan for: {{task}}"
  - name: plan
    role: planner
    provider_ref: plan
    prompt_template: "Plan: {{previous_output}} {{plan_feedback}}"
  - name: implement
    role: implementer
    provider_ref: code
    prompt_template: "Implement: {{previous_output}}"
  - name: review
    role: reviewer
    provider_ref: review
    prompt_template: "Review lens {{lens}}: {{previous_output}}"
    lenses:
      - specs-contract
      - reuse-cohesion
      - complexity-clarity
      - security-resilience
`

// e2eApplyMD is the Implementer's output carrying the obligatory apply.md
// sections, so the engine accepts it and the Reviewer can evaluate it.
const e2eApplyMD = `## Specs cubiertas
- S1 [x]

## Archivos
- code.go

## Verificación
- go test ./... -count=1 → ok

the implementation
`

// TestRunFlowE2EPlannerCheckpointImplementerReviewer is the proof-by-fire:
// Planner produces a plan and stops for human approval; the human approves;
// the Implementer applies TDD and emits apply.md; the Reviewer evaluates the
// four lenses and approves. The full PDD loop runs end to end.
func TestRunFlowE2EPlannerCheckpointImplementerReviewer(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(e2ePDDFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	pOrch := &scriptedProvider{name: "orch", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	pPlan := &scriptedProvider{name: "plan", resp: []run_flow.ProviderResponse{
		{Output: "the plan detail", DurationMs: 10},
	}}
	pImpl := &scriptedProvider{name: "code", resp: []run_flow.ProviderResponse{
		{Output: e2eApplyMD, DurationMs: 10},
	}}
	empty := run_flow.ProviderResponse{Output: "lens ok", DurationMs: 10}
	pRev := &scriptedProvider{name: "review", resp: []run_flow.ProviderResponse{
		empty, empty, empty, empty,
	}}

	sink := newMemorySink()
	svc := run_flow.NewService()

	// --- Phase 1: Planner runs and stops for human approval -------------
	pending, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "add a /ping endpoint",
		Providers: []run_flow.Provider{pOrch, pPlan, pImpl, pRev}, Sink: sink,
	})
	if err != nil {
		t.Fatalf("phase 1 (planner): %v", err)
	}
	if !pending.AwaitingPlanApproval {
		t.Fatalf("phase 1: expected AwaitingPlanApproval, got terminal=%q", pending.TerminalState)
	}
	if pending.PlanRevision != 1 {
		t.Fatalf("phase 1: expected PlanRevision 1, got %d", pending.PlanRevision)
	}
	if pImpl.CallCount() != 0 {
		t.Fatalf("phase 1: implementer ran %d times before approval, want 0", pImpl.CallCount())
	}

	// --- Phase 2: Human approves → Implementer → Reviewer --------------
	completed, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:     spec,
		Task:         "add a /ping endpoint",
		LineageID:    pending.Lineage.ID,
		PlanDecision: "approve",
		PlanRevision: 1,
		Providers:    []run_flow.Provider{pOrch, pPlan, pImpl, pRev},
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("phase 2 (approve+implement+review): %v", err)
	}
	if completed.TerminalState != sdomain.StateApproved {
		t.Fatalf("phase 2: terminal = %q, want approved", completed.TerminalState)
	}
	if pImpl.CallCount() != 1 {
		t.Fatalf("phase 2: implementer ran %d times, want exactly 1", pImpl.CallCount())
	}
	if pRev.CallCount() != 4 {
		t.Fatalf("phase 2: reviewer ran %d lens calls, want 4", pRev.CallCount())
	}
	if completed.Receipt.Schema != orchestration.SchemaReceipt {
		t.Fatalf("phase 2: receipt schema = %q", completed.Receipt.Schema)
	}
	if err := completed.Receipt.Validate(); err != nil {
		t.Fatalf("phase 2: Receipt.Validate: %v", err)
	}
}

// TestRunFlowImplementerOutputMissingApplyMDSectionsSynthesizesFallback covers
// S5: when the Implementer omits the obligatory apply.md sections, the engine
// no longer hard-fails. It synthesizes the apply.md from the git diff and the
// plan, preserves the real implementer output, appends a visible fallback
// marker, and continues to the reviewer.
func TestRunFlowImplementerOutputMissingApplyMDSectionsSynthesizesFallback(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	root := t.TempDir()
	if err := initTestGitRepo(t, root); err != nil {
		t.Fatalf("init git repo: %v", err)
	}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	// Implementer output without the required apply.md sections.
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "some code without the mandatory sections", DurationMs: 10},
	}}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: "lens output", DurationMs: 10},
		{Output: "lens output", DurationMs: 10},
		{Output: "lens output", DurationMs: 10},
		{Output: "lens output", DurationMs: 10},
	}}

	sink := newMemorySink()
	svc := run_flow.NewService()
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:     spec,
		Task:         "task",
		Providers:    []run_flow.Provider{pA, pB, pC},
		Sink:         sink,
		WorkspaceDir: root,
	})
	if err != nil {
		t.Fatalf("expected flow to continue with synthesized fallback, got: %v", err)
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal = %q, want approved", res.TerminalState)
	}
	// The reviewer must have run (the flow did not stop before review).
	if pC.CallCount() == 0 {
		t.Error("reviewer did not run (engine stopped before review)")
	}
	// The fallback marker and the real implementer output are preserved.
	var implOut string
	for _, s := range res.Lineage.StepsList() {
		if s.Kind == orchestration.StepKindImplementer {
			implOut = s.Output
			break
		}
	}
	if implOut == "" {
		t.Fatal("expected a recorded implementer step")
	}
	if !strings.Contains(implOut, "## Harness fallback") {
		t.Errorf("expected visible harness fallback marker:\n%s", implOut)
	}
	if !strings.Contains(implOut, "some code without the mandatory sections") {
		t.Errorf("expected real implementer output preserved:\n%s", implOut)
	}
}

func initTestGitRepo(t *testing.T, root string) error {
	t.Helper()
	for _, args := range [][]string{
		{"git", "init"},
		{"git", "config", "user.email", "t@example.com"},
		{"git", "config", "user.name", "T"},
		{"git", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = root
		// Scrub GIT_* environment variables so that git invocations in temp
		// repos do not inherit the hook context (GIT_DIR, GIT_WORK_TREE, etc.)
		// and accidentally operate on the parent repo.
		cmd.Env = scrubGitEnv(os.Environ())
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, out)
		}
	}
	return nil
}

// TestRunFlowImplementerReportsPlanIncoherenteReturnsToPlanning covers S2:
// when the Implementer reports that the plan is incoherent or unrealizable,
// the engine transitions to StateAwaitingPlanApproval (needs plan revision)
// instead of continuing to implementation or review, and does not fail with
// a generic error.
func TestRunFlowImplementerReportsPlanIncoherenteReturnsToPlanning(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	// Implementer reports plan incoherente.
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Plan incoherente\n\nEl plan no se puede cumplir porque el ticket pide una base de datos que el proyecto no tiene.\n", DurationMs: 10},
	}}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: "lens output", DurationMs: 10},
		{Output: "lens output", DurationMs: 10},
		{Output: "lens output", DurationMs: 10},
		{Output: "lens output", DurationMs: 10},
	}}

	sink := newMemorySink()
	svc := run_flow.NewService()
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB, pC}, Sink: sink,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.TerminalState != sdomain.StateAwaitingPlanApproval {
		t.Fatalf("terminal = %q, want StateAwaitingPlanApproval (plan incoherente)", res.TerminalState)
	}
	if !res.AwaitingPlanApproval {
		t.Error("AwaitingPlanApproval = false, want true")
	}
	// The reviewer must not have run.
	if pC.CallCount() != 0 {
		t.Errorf("reviewer ran %d times, want 0 (plan incoherente stops before review)", pC.CallCount())
	}
}
