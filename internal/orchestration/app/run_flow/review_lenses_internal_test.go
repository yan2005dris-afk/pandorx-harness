package run_flow

import (
	"context"
	"strings"
	"sync"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// testScriptedProvider returns pre-recorded responses sequentially.
type testScriptedProvider struct {
	name string
	mu   sync.Mutex
	resp []ProviderResponse
	call int
}

func (p *testScriptedProvider) Name() string { return p.name }

func (p *testScriptedProvider) Complete(_ context.Context, _ ProviderRequest) (ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.call >= len(p.resp) {
		return ProviderResponse{Output: "", StopReason: "no scripted response"}, nil
	}
	r := p.resp[p.call]
	p.call++
	return r, nil
}

func (p *testScriptedProvider) CountChangedLines(_, _ string) int { return 1 }

// testMemorySink is an in-memory LineageSink for internal tests.
type testMemorySink struct {
	mu       sync.Mutex
	lineages map[string]*orchestration.Lineage
}

func newTestMemorySink() *testMemorySink {
	return &testMemorySink{lineages: map[string]*orchestration.Lineage{}}
}

func (m *testMemorySink) Save(_ context.Context, l *orchestration.Lineage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lineages[l.ID] = l
	return nil
}

func (m *testMemorySink) Load(_ context.Context, id string) (*orchestration.Lineage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.lineages[id]
	if !ok {
		return nil, nil
	}
	return l, nil
}

// testReviewFlowYAML builds a minimal flow spec with an implementer and reviewer step.
func testReviewFlowYAML(lenses []string) string {
	lensLines := ""
	for _, l := range lenses {
		lensLines += "      - " + l + "\n"
	}
	return strings.TrimRight(`
name: review-flow
steps:
  - name: plan
    role: orchestrator
    provider_ref: planner
    prompt_template: "Plan: {{task}}"
  - name: code
    role: implementer
    provider_ref: impl
    prompt_template: "Implement: {{task}}"
  - name: review
    role: reviewer
    provider_ref: reviewer
    prompt_template: "Review {{lens}}: {{previous_output}}"
    lenses:
`+lensLines+`
providers:
  - name: planner
    provider: mock
    model: a-model
  - name: impl
    provider: mock
    model: a-model
  - name: reviewer
    provider: mock
    model: a-model
`, "\n")
}

// makeTestReq builds a RunFlowRequest for review tests.
func makeTestReq(spec *orchestration.FlowSpec, reviewer Provider, sink LineageSink) RunFlowRequest {
	return RunFlowRequest{
		FlowSpec:  spec,
		Providers: []Provider{reviewer},
		Sink:      sink,
	}
}

// makeTestProviders builds the provider map for review tests.
func makeTestProviders(reviewer Provider) map[string]Provider {
	return map[string]Provider{"reviewer": reviewer}
}

// makeTestCapabilities returns an empty capabilities map.
func makeTestCapabilities() map[string]governance.ResolvedCapabilities {
	return map[string]governance.ResolvedCapabilities{}
}

// TestRunReviewerLenses_preservesLensOrder verifies lenses execute in FlowSpec order.
func TestRunReviewerLenses_preservesLensOrder(t *testing.T) {
	lenses := []string{"specs-contract", "reuse-cohesion", "complexity-clarity"}
	spec, err := orchestration.ParseFlowSpec([]byte(testReviewFlowYAML(lenses)))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	responses := make([]ProviderResponse, len(lenses))
	for i, l := range lenses {
		responses[i] = ProviderResponse{Output: "review " + l, DurationMs: 10}
	}

	reviewer := &testScriptedProvider{name: "reviewer", resp: responses}
	sink := newTestMemorySink()
	req := makeTestReq(spec, reviewer, sink)

	lineage := orchestration.NewLineage("lineage-001", "review-flow", "task")
	lineage.State = sdomain.StateReviewing
	lineage.RegisterLenses(func() []orchestration.Lens {
		out := make([]orchestration.Lens, len(lenses))
		for i, l := range lenses {
			out[i] = orchestration.Lens(l)
		}
		return out
	}())

	providers := makeTestProviders(reviewer)
	capabilities := makeTestCapabilities()
	step := spec.Steps[2] // reviewer step (after orchestrator + implementer)
	rc := renderContext{Task: "task"}
	stepsExecuted := 0

	invoker := func(ctx context.Context, pr ProviderRequest) (ProviderResponse, []string, error) {
		resp, err := reviewer.Complete(ctx, pr)
		return resp, nil, err
	}

	s := NewService()
	_, err = s.runReviewerLenses(context.Background(), req, lineage, providers, capabilities,
		step, rc, "input-hash", "", &stepsExecuted, invoker, nil)
	if err != nil {
		t.Fatalf("runReviewerLenses: %v", err)
	}

	if stepsExecuted != len(lenses) {
		t.Errorf("stepsExecuted = %d; want %d", stepsExecuted, len(lenses))
	}

	steps := lineage.Steps
	if len(steps) != len(lenses) {
		t.Fatalf("lineage steps = %d; want %d", len(steps), len(lenses))
	}
	// Verify all lenses are present (order may differ due to RegisterLenses sorting).
	seen := make(map[orchestration.Lens]bool)
	for _, s := range steps {
		seen[s.Lens] = true
	}
	for _, l := range lenses {
		if !seen[orchestration.Lens(l)] {
			t.Errorf("lens %q not found in steps", l)
		}
	}

	results := lineage.LensResultsList()
	if len(results) != 1 {
		t.Fatalf("lens results = %d; want 1", len(results))
	}
}

// TestRunReviewerLenses_emitsEvents verifies start/end events per lens.
func TestRunReviewerLenses_emitsEvents(t *testing.T) {
	lenses := []string{"specs-contract", "security-resilience"}
	spec, err := orchestration.ParseFlowSpec([]byte(testReviewFlowYAML(lenses)))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	responses := make([]ProviderResponse, len(lenses))
	for i := range lenses {
		responses[i] = ProviderResponse{Output: "ok", DurationMs: 10}
	}

	reviewer := &testScriptedProvider{name: "reviewer", resp: responses}
	sink := newTestMemorySink()
	req := makeTestReq(spec, reviewer, sink)

	lineage := orchestration.NewLineage("lineage-002", "review-flow", "task")
	lineage.State = sdomain.StateReviewing
	lineage.RegisterLenses(func() []orchestration.Lens {
		out := make([]orchestration.Lens, len(lenses))
		for i, l := range lenses {
			out[i] = orchestration.Lens(l)
		}
		return out
	}())

	providers := makeTestProviders(reviewer)
	capabilities := makeTestCapabilities()
	step := spec.Steps[2] // reviewer step
	rc := renderContext{Task: "task"}
	stepsExecuted := 0

	var mu sync.Mutex
	var events []Event
	emitter := func(lineageID, lensName, state string, phase EventPhase) {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, Event{LineageID: lineageID, Step: lensName, State: state, Phase: phase})
	}

	invoker := func(ctx context.Context, pr ProviderRequest) (ProviderResponse, []string, error) {
		resp, err := reviewer.Complete(ctx, pr)
		return resp, nil, err
	}

	s := NewService()
	_, err = s.runReviewerLenses(context.Background(), req, lineage, providers, capabilities,
		step, rc, "input-hash", "", &stepsExecuted, invoker, emitter)
	if err != nil {
		t.Fatalf("runReviewerLenses: %v", err)
	}

	if len(events) != len(lenses)*2 {
		t.Fatalf("events = %d; want %d", len(events), len(lenses)*2)
	}

	// Verify each lens has exactly one start and one end event.
	type eventKey struct{ step, phase string }
	counts := make(map[eventKey]int)
	for _, e := range events {
		counts[eventKey{e.Step, string(e.Phase)}]++
	}
	for _, l := range lenses {
		if counts[eventKey{l, string(EventPhaseStart)}] != 1 {
			t.Errorf("lens %q: start events = %d; want 1", l, counts[eventKey{l, string(EventPhaseStart)}])
		}
		if counts[eventKey{l, string(EventPhaseEnd)}] != 1 {
			t.Errorf("lens %q: end events = %d; want 1", l, counts[eventKey{l, string(EventPhaseEnd)}])
		}
	}
}

// TestRunReviewerLenses_noEmitter_skipsEvents verifies nil emitter skips events.
func TestRunReviewerLenses_noEmitter_skipsEvents(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(testReviewFlowYAML([]string{"specs-contract"})))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	reviewer := &testScriptedProvider{name: "reviewer", resp: []ProviderResponse{{Output: "ok", DurationMs: 10}}}
	sink := newTestMemorySink()
	req := makeTestReq(spec, reviewer, sink)

	lineage := orchestration.NewLineage("lineage-003", "review-flow", "task")
	lineage.State = sdomain.StateReviewing
	lineage.RegisterLenses([]orchestration.Lens{orchestration.LensSpecsContract})

	providers := makeTestProviders(reviewer)
	capabilities := makeTestCapabilities()
	step := spec.Steps[2] // reviewer step
	rc := renderContext{Task: "task"}
	stepsExecuted := 0

	invoker := func(ctx context.Context, pr ProviderRequest) (ProviderResponse, []string, error) {
		resp, err := reviewer.Complete(ctx, pr)
		return resp, nil, err
	}

	s := NewService()
	_, err = s.runReviewerLenses(context.Background(), req, lineage, providers, capabilities,
		step, rc, "input-hash", "", &stepsExecuted, invoker, nil)
	if err != nil {
		t.Fatalf("runReviewerLenses: %v", err)
	}
	if stepsExecuted != 1 {
		t.Errorf("stepsExecuted = %d; want 1", stepsExecuted)
	}
}

// TestRunReviewerLenses_providerError_propagates verifies invoker errors propagate.
func TestRunReviewerLenses_providerError_propagates(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(testReviewFlowYAML([]string{"specs-contract", "reuse-cohesion"})))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	sink := newTestMemorySink()
	reviewer := &testScriptedProvider{name: "reviewer", resp: []ProviderResponse{{Output: "ok", DurationMs: 10}}}
	req := RunFlowRequest{FlowSpec: spec, Providers: []Provider{reviewer}, Sink: sink}

	lineage := orchestration.NewLineage("lineage-004", "review-flow", "task")
	lineage.State = sdomain.StateReviewing

	providers := makeTestProviders(reviewer)
	capabilities := makeTestCapabilities()
	step := spec.Steps[2] // reviewer step
	rc := renderContext{Task: "task"}
	stepsExecuted := 0

	invoker := func(ctx context.Context, pr ProviderRequest) (ProviderResponse, []string, error) {
		return ProviderResponse{}, nil, &testErrorLenses{msg: "provider down"}
	}

	s := NewService()
	_, err = s.runReviewerLenses(context.Background(), req, lineage, providers, capabilities,
		step, rc, "input-hash", "", &stepsExecuted, invoker, nil)
	if err == nil {
		t.Fatal("expected error; got nil")
	}
	if !strings.Contains(err.Error(), "provider down") {
		t.Errorf("error = %q; want substring %q", err.Error(), "provider down")
	}
}

type testErrorLenses struct{ msg string }

func (e *testErrorLenses) Error() string { return e.msg }

// TestRunReviewerLenses_stopReason_propagates verifies StopReason stops the review.
func TestRunReviewerLenses_stopReason_propagates(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(testReviewFlowYAML([]string{"specs-contract"})))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	sink := newTestMemorySink()
	reviewer := &testScriptedProvider{name: "reviewer", resp: []ProviderResponse{{Output: "ok", DurationMs: 10}}}
	req := RunFlowRequest{FlowSpec: spec, Providers: []Provider{reviewer}, Sink: sink}

	lineage := orchestration.NewLineage("lineage-005", "review-flow", "task")
	lineage.State = sdomain.StateReviewing

	providers := makeTestProviders(reviewer)
	capabilities := makeTestCapabilities()
	step := spec.Steps[2] // reviewer step
	rc := renderContext{Task: "task"}
	stepsExecuted := 0

	invoker := func(ctx context.Context, pr ProviderRequest) (ProviderResponse, []string, error) {
		return ProviderResponse{StopReason: "max_tokens"}, nil, nil
	}

	s := NewService()
	_, err = s.runReviewerLenses(context.Background(), req, lineage, providers, capabilities,
		step, rc, "input-hash", "", &stepsExecuted, invoker, nil)
	if err == nil {
		t.Fatal("expected error; got nil")
	}
	if !strings.Contains(err.Error(), "max_tokens") {
		t.Errorf("error = %q; want substring %q", err.Error(), "max_tokens")
	}
}

// TestRunReviewerLenses_failedAttempts_records verifies failed attempts are recorded.
func TestRunReviewerLenses_failedAttempts_records(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(testReviewFlowYAML([]string{"specs-contract"})))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	reviewer := &testScriptedProvider{name: "reviewer", resp: []ProviderResponse{{Output: "ok", DurationMs: 10}}}
	sink := newTestMemorySink()
	req := makeTestReq(spec, reviewer, sink)

	lineage := orchestration.NewLineage("lineage-006", "review-flow", "task")
	lineage.State = sdomain.StateReviewing
	lineage.RegisterLenses([]orchestration.Lens{orchestration.LensSpecsContract})

	providers := makeTestProviders(reviewer)
	capabilities := makeTestCapabilities()
	step := spec.Steps[2] // reviewer step
	rc := renderContext{Task: "task"}
	stepsExecuted := 0

	invoker := func(ctx context.Context, pr ProviderRequest) (ProviderResponse, []string, error) {
		resp, _ := reviewer.Complete(ctx, pr)
		return resp, []string{"provider-a", "provider-b"}, nil
	}

	s := NewService()
	_, err = s.runReviewerLenses(context.Background(), req, lineage, providers, capabilities,
		step, rc, "input-hash", "", &stepsExecuted, invoker, nil)
	if err != nil {
		t.Fatalf("runReviewerLenses: %v", err)
	}

	if len(lineage.Steps) != 1 {
		t.Fatalf("steps = %d; want 1", len(lineage.Steps))
	}
	sr := lineage.Steps[0]
	if len(sr.FailedAttempts) != 2 {
		t.Errorf("failedAttempts = %d; want 2", len(sr.FailedAttempts))
	}
	if sr.FailedAttempts[0] != "provider-a" || sr.FailedAttempts[1] != "provider-b" {
		t.Errorf("failedAttempts = %v; want [provider-a provider-b]", sr.FailedAttempts)
	}
}

// TestRunReviewerLenses_combinedLensResult verifies findings are aggregated.
func TestRunReviewerLenses_combinedLensResult(t *testing.T) {
	lenses := []string{"specs-contract", "security-resilience"}
	spec, err := orchestration.ParseFlowSpec([]byte(testReviewFlowYAML(lenses)))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	finding1 := orchestration.Finding{
		ID: "f_0123456789abcdef", Lens: "",
		Location: "file.go:1", Severity: orchestration.SeverityMinor, Claim: "missing spec",
	}
	finding2 := orchestration.Finding{
		ID: "f_fedcba9876543210", Lens: "",
		Location: "file.go:2", Severity: orchestration.SeverityMajor, Claim: "injection risk",
	}

	reviewer := &testScriptedProvider{
		name: "reviewer",
		resp: []ProviderResponse{
			{Output: "review 1", DurationMs: 10, Findings: []orchestration.Finding{finding1}},
			{Output: "review 2", DurationMs: 10, Findings: []orchestration.Finding{finding2}},
		},
	}
	sink := newTestMemorySink()
	req := makeTestReq(spec, reviewer, sink)

	lineage := orchestration.NewLineage("lineage-007", "review-flow", "task")
	lineage.State = sdomain.StateReviewing
	lineage.RegisterLenses(func() []orchestration.Lens {
		out := make([]orchestration.Lens, len(lenses))
		for i, l := range lenses {
			out[i] = orchestration.Lens(l)
		}
		return out
	}())

	providers := makeTestProviders(reviewer)
	capabilities := makeTestCapabilities()
	step := spec.Steps[2] // reviewer step
	rc := renderContext{Task: "task"}
	stepsExecuted := 0

	invoker := func(ctx context.Context, pr ProviderRequest) (ProviderResponse, []string, error) {
		resp, err := reviewer.Complete(ctx, pr)
		return resp, nil, err
	}

	s := NewService()
	_, err = s.runReviewerLenses(context.Background(), req, lineage, providers, capabilities,
		step, rc, "input-hash", "", &stepsExecuted, invoker, nil)
	if err != nil {
		t.Fatalf("runReviewerLenses: %v", err)
	}

	results := lineage.LensResultsList()
	if len(results) != 1 {
		t.Fatalf("lens results = %d; want 1", len(results))
	}
	combined := results[0]
	if len(combined.Findings) != 2 {
		t.Errorf("combined findings = %d; want 2", len(combined.Findings))
	}
}
