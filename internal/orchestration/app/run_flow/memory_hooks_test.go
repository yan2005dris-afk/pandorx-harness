package run_flow_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// decisionRecord captures one RecordDecision call.
type decisionRecord struct {
	kind      string
	title     string
	body      string
	sourceURL string
}

// fakeDecisionRecorder is an in-memory DecisionRecorder for post-hook tests.
type fakeDecisionRecorder struct {
	mu      sync.Mutex
	records []decisionRecord
	err     error
}

func (f *fakeDecisionRecorder) RecordDecision(_ context.Context, kind, title, body, sourceURL string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.records = append(f.records, decisionRecord{kind: kind, title: title, body: body, sourceURL: sourceURL})
	return nil
}

func (f *fakeDecisionRecorder) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.records)
}

func (f *fakeDecisionRecorder) all() []decisionRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]decisionRecord, len(f.records))
	copy(out, f.records)
	return out
}

// workLogRecord captures one RecordWork call.
type workLogRecord struct {
	kind   string
	title  string
	body   string
	status string
}

// fakeWorkLogRecorder is an in-memory WorkLogRecorder for the post-hook
// fallback path.
type fakeWorkLogRecorder struct {
	mu      sync.Mutex
	records []workLogRecord
	err     error
}

func (f *fakeWorkLogRecorder) RecordWork(_ context.Context, kind, title, body, status string, _ []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.records = append(f.records, workLogRecord{kind: kind, title: title, body: body, status: status})
	return nil
}

func (f *fakeWorkLogRecorder) byKind(kind string) []workLogRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []workLogRecord
	for _, r := range f.records {
		if r.kind == kind {
			out = append(out, r)
		}
	}
	return out
}

const memoryHookApplyMD = "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./internal/orchestration/run_flow/... -count=1 → ok\n\nthe implementation\n"

const memoryHookApplyMDWithDecisions = "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./internal/orchestration/run_flow/... -count=1 → ok\n\n## Decisiones\n- Use PostgreSQL for ACID compliance in the billing module\n"

const memoryHookPlannerFlowYAML = `
name: memory-hook-pdd-flow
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
    prompt_template: "Plan: {{previous_output}}"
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

// S1: the orchestrator turn receives the retrieved memory automatically, in
// the canonical "[Contexto recordado del proyecto]:" block, and exposes it
// as the {{retrieved_context}} variable for providers to inspect.
func TestMemoryPreHookInjectsIntoOrchestratorPrompt(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	retriever := &staticRetriever{result: "- [memory/decision] Use PostgreSQL — ACID compliance required"}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "the plan"}}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{{Output: memoryHookApplyMD}}}
	empty := run_flow.ProviderResponse{Output: "lens ok"}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{empty, empty, empty, empty}}

	svc := run_flow.NewService().WithContextRetriever(retriever)
	sink := newMemorySink()
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:  spec,
		Task:      "add billing",
		Providers: []run_flow.Provider{pA, pB, pC},
		Sink:      sink,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal = %q, want approved", res.TerminalState)
	}
	if len(pA.requests) != 1 {
		t.Fatalf("orchestrator received %d requests, want 1", len(pA.requests))
	}
	prompt := pA.requests[0].Prompt
	if !strings.Contains(prompt, run_flow.MemoryHookHeader) {
		t.Errorf("orchestrator prompt missing memory hook header:\n%s", prompt)
	}
	if !strings.Contains(prompt, "Use PostgreSQL — ACID compliance required") {
		t.Errorf("orchestrator prompt missing retrieved memory:\n%s", prompt)
	}
	if !strings.Contains(prompt, "Plan for: add billing") {
		t.Errorf("orchestrator prompt lost the original template text:\n%s", prompt)
	}
	// The variable carries the formatted block for providers that inspect it.
	if got := pA.requests[0].Vars["retrieved_context"]; !strings.Contains(got, "Use PostgreSQL") {
		t.Errorf("retrieved_context var = %q, want the formatted retrieved memory", got)
	}
	if !strings.Contains(pA.requests[0].Vars["retrieved_context"], run_flow.MemoryHookHeader) {
		t.Errorf("retrieved_context var missing the canonical header, got %q", pA.requests[0].Vars["retrieved_context"])
	}
	// The query is driven by the task keywords.
	if len(retriever.queries) == 0 || retriever.queries[0] != "add billing" {
		t.Errorf("expected first query to be the task, got %v", retriever.queries)
	}
}

// S1: the implementer turn also receives the retrieved memory automatically,
// so small/fast models get prior decisions without a manual search_memory
// call.
func TestMemoryPreHookInjectsIntoImplementerPrompt(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	retriever := &staticRetriever{result: "- [memory/gotcha] bcrypt salt rounds too high in auth"}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "the plan"}}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{{Output: memoryHookApplyMD}}}
	empty := run_flow.ProviderResponse{Output: "lens ok"}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{empty, empty, empty, empty}}

	svc := run_flow.NewService().WithContextRetriever(retriever)
	sink := newMemorySink()
	if _, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:  spec,
		Task:      "hardening auth",
		Providers: []run_flow.Provider{pA, pB, pC},
		Sink:      sink,
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(pB.requests) != 1 {
		t.Fatalf("implementer received %d requests, want 1", len(pB.requests))
	}
	prompt := pB.requests[0].Prompt
	if !strings.Contains(prompt, run_flow.MemoryHookHeader) {
		t.Errorf("implementer prompt missing memory hook header:\n%s", prompt)
	}
	if !strings.Contains(prompt, "bcrypt salt rounds too high") {
		t.Errorf("implementer prompt missing retrieved memory:\n%s", prompt)
	}
	// Every memory-dependent role saw the same task-driven query.
	if len(retriever.queries) < 2 {
		t.Fatalf("expected queries from orchestrator and implementer, got %v", retriever.queries)
	}
	for _, q := range retriever.queries {
		if q != "hardening auth" {
			t.Errorf("query = %q, want the task keywords %q", q, "hardening auth")
		}
	}
}

// S1: when the template places {{retrieved_context}} itself, the block
// appears exactly once — the variable carries it, and the automatic prepend
// must not duplicate it.
func TestMemoryPreHookRetrievedContextVariableIsNotDuplicated(t *testing.T) {
	const yaml = `
name: memory-var-flow
providers:
  - name: a
    provider: mock
    model: opus-4
  - name: b
    provider: mock
    model: sonnet-4
  - name: c
    provider: mock
    model: haiku-4
steps:
  - name: plan
    role: orchestrator
    provider_ref: a
    prompt_template: "Plan for: {{task}}\n{{retrieved_context}}"
  - name: code
    role: implementer
    provider_ref: b
    prompt_template: "Implement {{retrieved_context}} :: {{previous_output}}"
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
	spec, err := orchestration.ParseFlowSpec([]byte(yaml))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	retriever := &staticRetriever{result: "UNIQUE_MEMORY_MARKER_XYZ"}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "the plan"}}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{{Output: memoryHookApplyMD}}}
	empty := run_flow.ProviderResponse{Output: "lens ok"}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{empty, empty, empty, empty}}

	svc := run_flow.NewService().WithContextRetriever(retriever)
	sink := newMemorySink()
	if _, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:  spec,
		Task:      "var flow task",
		Providers: []run_flow.Provider{pA, pB, pC},
		Sink:      sink,
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	for name, p := range map[string]*scriptedProvider{"orchestrator": pA, "implementer": pB} {
		if len(p.requests) != 1 {
			t.Fatalf("%s received %d requests, want 1", name, len(p.requests))
		}
		prompt := p.requests[0].Prompt
		if n := strings.Count(prompt, "UNIQUE_MEMORY_MARKER_XYZ"); n != 1 {
			t.Errorf("%s prompt contains the retrieved memory %d times, want exactly 1 (no duplication):\n%s", name, n, prompt)
		}
		if n := strings.Count(prompt, run_flow.MemoryHookHeader); n != 1 {
			t.Errorf("%s prompt contains the memory hook header %d times, want exactly 1:\n%s", name, n, prompt)
		}
		if strings.Contains(prompt, "{{retrieved_context}}") {
			t.Errorf("%s prompt still contains the unrendered placeholder:\n%s", name, prompt)
		}
	}
}

// Without a retriever, the orchestrator still receives its role guidance.
func TestOrchestratorGuidanceWithoutMemoryRetriever(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "the plan"}}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{{Output: memoryHookApplyMD}}}
	empty := run_flow.ProviderResponse{Output: "lens ok"}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{empty, empty, empty, empty}}

	svc := run_flow.NewService()
	sink := newMemorySink()
	if _, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:  spec,
		Task:      "plain task",
		Providers: []run_flow.Provider{pA, pB, pC},
		Sink:      sink,
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	for _, instruction := range []string{
		"Plan for: plain task",
		"arquitectura, desarrollo y QA sénior",
		"Si delegas",
		"Si implementas",
		"pausa el paso afectado",
		"qué observación lo refutaría",
		"límite de correcciones",
		"cierra la tarea",
		orchestration.PlanVerificationInstructions,
		"Discrepa con evidencia",
		"versión efectiva",
		"remember_project",
		"remember_knowledge",
	} {
		if !strings.Contains(pA.requests[0].Prompt, instruction) {
			t.Errorf("orchestrator prompt missing %q", instruction)
		}
	}
	if strings.Contains(pB.requests[0].Prompt, "Discrepa con evidencia") {
		t.Error("implementer prompt contains orchestrator guidance")
	}
	if strings.Contains(pB.requests[0].Prompt, run_flow.MemoryHookHeader) {
		t.Fatalf("implementer prompt unexpectedly carries a memory block:\n%s", pB.requests[0].Prompt)
	}
}

// S1: an empty retrieval leaves prompts byte-identical to running without a
// retriever at all.
func TestMemoryPreHookEmptyRetrievalLeavesPromptsUnchanged(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	run := func(retriever run_flow.ContextRetriever) (*scriptedProvider, *scriptedProvider) {
		pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "the plan"}}}
		pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{{Output: memoryHookApplyMD}}}
		empty := run_flow.ProviderResponse{Output: "lens ok"}
		pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{empty, empty, empty, empty}}
		svc := run_flow.NewService()
		if retriever != nil {
			svc = svc.WithContextRetriever(retriever)
		}
		if _, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
			FlowSpec:  spec,
			Task:      "empty task",
			Providers: []run_flow.Provider{pA, pB, pC},
			Sink:      newMemorySink(),
		}); err != nil {
			t.Fatalf("Run: %v", err)
		}
		return pA, pB
	}

	orchWithEmpty, implWithEmpty := run(&staticRetriever{result: ""})
	orchWithout, implWithout := run(nil)

	// The orchestrator prompt renders from {{task}} alone, so it is
	// byte-identical between the two runs. The implementer prompt carries
	// the previous-output reference (with per-run step/lineage IDs), so
	// byte identity is impossible across runs; the contract is that
	// neither carries a memory block.
	if orchWithEmpty.requests[0].Prompt != orchWithout.requests[0].Prompt {
		t.Errorf("orchestrator prompt differs between empty retrieval and no retriever:\nempty=%q\nnone=%q",
			orchWithEmpty.requests[0].Prompt, orchWithout.requests[0].Prompt)
	}
	for name, p := range map[string]*scriptedProvider{"with-empty": implWithEmpty, "without": implWithout} {
		if strings.Contains(p.requests[0].Prompt, run_flow.MemoryHookHeader) {
			t.Errorf("implementer prompt (%s) carries a memory block after empty/nil retrieval:\n%s", name, p.requests[0].Prompt)
		}
	}
	// The retrieved_context variable is empty in both cases.
	if got := orchWithEmpty.requests[0].Vars["retrieved_context"]; got != "" {
		t.Errorf("orchestrator retrieved_context var = %q, want empty", got)
	}
	if got := implWithEmpty.requests[0].Vars["retrieved_context"]; got != "" {
		t.Errorf("implementer retrieved_context var = %q, want empty", got)
	}
}

// S1 + resilience (plan §6): a failing retriever degrades gracefully — the
// flow succeeds and no memory block is injected.
func TestMemoryPreHookFailingRetrieverDoesNotFailFlow(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	retriever := &staticRetriever{err: errors.New("memory db is locked")}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "the plan"}}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{{Output: memoryHookApplyMD}}}
	empty := run_flow.ProviderResponse{Output: "lens ok"}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{empty, empty, empty, empty}}

	svc := run_flow.NewService().WithContextRetriever(retriever)
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:  spec,
		Task:      "resilient task",
		Providers: []run_flow.Provider{pA, pB, pC},
		Sink:      newMemorySink(),
	})
	if err != nil {
		t.Fatalf("Run with failing retriever: %v", err)
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal = %q, want approved", res.TerminalState)
	}
	if strings.Contains(pA.requests[0].Prompt, run_flow.MemoryHookHeader) {
		t.Fatalf("orchestrator prompt carries memory after a retriever failure:\n%s", pA.requests[0].Prompt)
	}
	if strings.Contains(pB.requests[0].Prompt, run_flow.MemoryHookHeader) {
		t.Fatalf("implementer prompt carries memory after a retriever failure:\n%s", pB.requests[0].Prompt)
	}
}

// S2: ExtractDecisionFromOutput recognises the supported markers and reports
// none when the output declares nothing.
func TestExtractDecisionFromOutput(t *testing.T) {
	tests := []struct {
		name       string
		output     string
		wantOK     bool
		wantTitle  string
		wantBodyIn string
	}{
		{
			name:       "decisiones section",
			output:     "## Specs cubiertas\n- S1\n\n## Decisiones\n- Use PostgreSQL for ACID compliance\n",
			wantOK:     true,
			wantTitle:  "Use PostgreSQL for ACID compliance",
			wantBodyIn: "Use PostgreSQL for ACID compliance",
		},
		{
			name:       "decisiones section with colon and english heading",
			output:     "## Architectural Decisions:\nUse SQLite WAL mode.\n",
			wantOK:     true,
			wantTitle:  "Use SQLite WAL mode.",
			wantBodyIn: "Use SQLite WAL mode.",
		},
		{
			name:       "inline decision marker with accent",
			output:     "plan detail\nDecisión: Use Redis for session cache\n",
			wantOK:     true,
			wantTitle:  "Use Redis for session cache",
			wantBodyIn: "Use Redis for session cache",
		},
		{
			name:       "inline decision marker in english",
			output:     "plan detail\n- Decision: adopt hexagonal architecture\n",
			wantOK:     true,
			wantTitle:  "adopt hexagonal architecture",
			wantBodyIn: "adopt hexagonal architecture",
		},
		{
			name:   "no decision declared",
			output: memoryHookApplyMD,
			wantOK: false,
		},
		{
			name:   "empty output",
			output: "   \n",
			wantOK: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			title, body, ok := run_flow.ExtractDecisionFromOutput(tc.output)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (body=%q)", ok, tc.wantOK, body)
			}
			if tc.wantOK {
				if title != tc.wantTitle {
					t.Errorf("title = %q, want %q", title, tc.wantTitle)
				}
				if !strings.Contains(body, tc.wantBodyIn) {
					t.Errorf("body = %q, want it to contain %q", body, tc.wantBodyIn)
				}
			}
		})
	}
}

// S2: a completed implementer apply.md with a "## Decisiones" section is
// captured automatically into the DecisionRecorder with a canonical
// source_url, without any prompt instruction.
func TestMemoryPostHookCapturesImplementerDecision(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	recorder := &fakeDecisionRecorder{}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "the plan"}}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{{Output: memoryHookApplyMDWithDecisions}}}
	empty := run_flow.ProviderResponse{Output: "lens ok"}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{empty, empty, empty, empty}}

	svc := run_flow.NewService().WithDecisionRecorder(recorder)
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:  spec,
		Task:      "billing",
		Providers: []run_flow.Provider{pA, pB, pC},
		Sink:      newMemorySink(),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal = %q, want approved", res.TerminalState)
	}
	if got := recorder.count(); got != 1 {
		t.Fatalf("decision records = %d, want 1 (%+v)", got, recorder.all())
	}
	rec := recorder.all()[0]
	if rec.kind != "decision" {
		t.Errorf("kind = %q, want %q", rec.kind, "decision")
	}
	if !strings.Contains(rec.title, "Use PostgreSQL") {
		t.Errorf("title = %q, want the declared decision", rec.title)
	}
	if !strings.Contains(rec.body, "Use PostgreSQL for ACID compliance") {
		t.Errorf("body = %q, want the decision body", rec.body)
	}
	// Without a work-item slug the canonical provenance points at the step.
	if !strings.HasPrefix(rec.sourceURL, "lineage:") || !strings.Contains(rec.sourceURL, "/step:code") {
		t.Errorf("source_url = %q, want lineage:…/step:code", rec.sourceURL)
	}
}

// S2: with a work-item slug the canonical source_url points at the apply.md
// artifact of that work item.
func TestMemoryPostHookUsesWorkItemSourceURL(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	recorder := &fakeDecisionRecorder{}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "the plan"}}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{{Output: memoryHookApplyMDWithDecisions}}}
	empty := run_flow.ProviderResponse{Output: "lens ok"}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{empty, empty, empty, empty}}

	svc := run_flow.NewService().WithDecisionRecorder(recorder)
	if _, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:      spec,
		Task:          "billing",
		Providers:     []run_flow.Provider{pA, pB, pC},
		Sink:          newMemorySink(),
		LearningsSlug: "automated-memory-hooks",
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := recorder.count(); got != 1 {
		t.Fatalf("decision records = %d, want 1", got)
	}
	if got := recorder.all()[0].sourceURL; got != "pdd/active/automated-memory-hooks/apply.md" {
		t.Errorf("source_url = %q, want pdd/active/automated-memory-hooks/apply.md", got)
	}
}

// S2: a completed plan output with an inline decision marker is captured
// with a plan.md source_url.
func TestMemoryPostHookCapturesPlannerDecision(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(memoryHookPlannerFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	recorder := &fakeDecisionRecorder{}
	pOrch := &scriptedProvider{name: "orch", resp: []run_flow.ProviderResponse{{Output: "coord output"}}}
	pPlan := &scriptedProvider{name: "plan", resp: []run_flow.ProviderResponse{{Output: "plan detail\nDecision: Use SQLite in WAL mode with busy_timeout\n"}}}
	pImpl := &scriptedProvider{name: "code", resp: []run_flow.ProviderResponse{{Output: "impl output"}}}
	pRev := &scriptedProvider{name: "review", resp: []run_flow.ProviderResponse{{Output: "ok"}}}

	svc := run_flow.NewService().WithDecisionRecorder(recorder)
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:      spec,
		Task:          "planner decision task",
		Providers:     []run_flow.Provider{pOrch, pPlan, pImpl, pRev},
		Sink:          newMemorySink(),
		LearningsSlug: "automated-memory-hooks",
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.TerminalState != sdomain.StateAwaitingPlanApproval {
		t.Fatalf("terminal = %q, want awaiting_plan_approval", res.TerminalState)
	}
	if got := recorder.count(); got != 1 {
		t.Fatalf("decision records = %d, want 1 (planner only, got %+v)", got, recorder.all())
	}
	rec := recorder.all()[0]
	if !strings.Contains(rec.body, "Use SQLite in WAL mode") {
		t.Errorf("body = %q, want the planner decision", rec.body)
	}
	if got := rec.sourceURL; got != "pdd/active/automated-memory-hooks/plan.md" {
		t.Errorf("source_url = %q, want pdd/active/automated-memory-hooks/plan.md", got)
	}
}

// S2: without a DecisionRecorder the post-hook falls back to the
// WorkLogRecorder with kind "decision".
func TestMemoryPostHookFallsBackToWorkLogRecorder(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	workLog := &fakeWorkLogRecorder{}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "the plan"}}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{{Output: memoryHookApplyMDWithDecisions}}}
	empty := run_flow.ProviderResponse{Output: "lens ok"}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{empty, empty, empty, empty}}

	svc := run_flow.NewService().WithWorkLogRecorder(workLog)
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:  spec,
		Task:      "fallback task",
		Providers: []run_flow.Provider{pA, pB, pC},
		Sink:      newMemorySink(),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal = %q, want approved", res.TerminalState)
	}
	decisions := workLog.byKind("decision")
	if len(decisions) != 1 {
		t.Fatalf("work-log decision records = %d, want 1 (final task record is separate)", len(decisions))
	}
	if !strings.Contains(decisions[0].body, "Use PostgreSQL") {
		t.Errorf("decision body = %q, want the captured decision", decisions[0].body)
	}
}

// S2: outputs that declare no decision record nothing.
func TestMemoryPostHookWithoutDecisionDeclaresNothing(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	recorder := &fakeDecisionRecorder{}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "the plan"}}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{{Output: memoryHookApplyMD}}}
	empty := run_flow.ProviderResponse{Output: "lens ok"}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{empty, empty, empty, empty}}

	svc := run_flow.NewService().WithDecisionRecorder(recorder)
	if _, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:  spec,
		Task:      "no decision task",
		Providers: []run_flow.Provider{pA, pB, pC},
		Sink:      newMemorySink(),
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := recorder.count(); got != 0 {
		t.Fatalf("decision records = %d, want 0 when no decision is declared", got)
	}
}

// S2 + resilience (plan §6): a failing DecisionRecorder never fails the run.
func TestMemoryPostHookFailingRecorderDoesNotFailFlow(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	recorder := &fakeDecisionRecorder{err: errors.New("project db is locked")}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "the plan"}}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{{Output: memoryHookApplyMDWithDecisions}}}
	empty := run_flow.ProviderResponse{Output: "lens ok"}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{empty, empty, empty, empty}}

	svc := run_flow.NewService().WithDecisionRecorder(recorder)
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:  spec,
		Task:      "recorder failure task",
		Providers: []run_flow.Provider{pA, pB, pC},
		Sink:      newMemorySink(),
	})
	if err != nil {
		t.Fatalf("Run with failing recorder: %v", err)
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal = %q, want approved despite the recorder failure", res.TerminalState)
	}
}
