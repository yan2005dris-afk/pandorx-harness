package run_flow_test

import (
	"context"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

type staticRetriever struct {
	result  string
	err     error
	queries []string
}

func (r *staticRetriever) RetrieveContext(_ context.Context, query string) (string, error) {
	r.queries = append(r.queries, query)
	return r.result, r.err
}

const retrievalTestFlowYAML = `
name: retrieval-flow
providers:
  - name: coordinator
    provider: claude
    model: opus
  - name: planner
    provider: claude
    model: sonnet
  - name: implementer
    provider: opencode
    model: gpt
  - name: reviewer
    provider: gemini
    model: gemini
steps:
  - name: coordinate
    role: orchestrator
    provider_ref: coordinator
    prompt_template: "Coordinate: {{task}}"
  - name: plan
    role: planner
    provider_ref: planner
    prompt_template: "Plan: {{task}}"
  - name: implement
    role: implementer
    provider_ref: implementer
    prompt_template: "Implement: {{previous_output}}"
  - name: review
    role: reviewer
    provider_ref: reviewer
    prompt_template: "Review {{lens}}: {{previous_output}}"
    lenses: [specs-contract]
`

func TestThePlannerReceivesTheRetrievedContext(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(retrievalTestFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	retriever := &staticRetriever{
		result: "- [memory/decision] Use PostgreSQL — ACID compliance required\n- [lineage/step] [flow-1] step-1 — implemented jwt auth",
	}

	orchestrator := &scriptedProvider{name: "coordinator", resp: []run_flow.ProviderResponse{{Output: "coord output"}}}
	planner := &scriptedProvider{name: "planner", resp: []run_flow.ProviderResponse{{Output: "plan revision 1"}}}
	implementer := &scriptedProvider{name: "implementer", resp: []run_flow.ProviderResponse{{Output: "impl output"}}}
	reviewer := &scriptedProvider{name: "reviewer", resp: []run_flow.ProviderResponse{{Output: "ok"}}}

	providers := []run_flow.Provider{orchestrator, planner, implementer, reviewer}
	sink := newMemorySink()
	svc := run_flow.NewService().WithContextRetriever(retriever)
	ctx := context.Background()

	res, err := svc.Run(ctx, run_flow.RunFlowRequest{
		Task:      "Build auth service",
		FlowSpec:  spec,
		Providers: providers,
		Sink:      sink,
	})
	if err != nil {
		t.Fatalf("svc.Run: %v", err)
	}

	if res.TerminalState != sdomain.StateAwaitingPlanApproval {
		t.Fatalf("expected state awaiting_plan_approval, got %s", res.TerminalState)
	}

	if len(retriever.queries) == 0 {
		t.Fatalf("expected at least one query, got none")
	}
	for _, q := range retriever.queries {
		if q != "Build auth service" {
			t.Fatalf("expected every query to be 'Build auth service', got %v", retriever.queries)
		}
	}
	// The planner prompt carries both the #272 canonical header and the
	// legacy retrieved-context sub-heading (kept for compatibility).
	if len(planner.requests) == 0 {
		t.Fatalf("planner received no requests")
	}
	plannerPrompt := planner.requests[0].Prompt
	for _, phrase := range []string{"risk-based test strategy", "property-based", "mutation testing", "justify relevant omissions"} {
		if !strings.Contains(plannerPrompt, phrase) {
			t.Errorf("planner prompt missing %q", phrase)
		}
	}
	header := "## Retrieved context (project memory and previous lineages)"
	if !strings.Contains(plannerPrompt, run_flow.MemoryHookHeader) {
		t.Errorf("expected prompt to contain the canonical memory hook header %q, got:\n%s", run_flow.MemoryHookHeader, plannerPrompt)
	}
	if !strings.Contains(plannerPrompt, header) {
		t.Errorf("expected prompt to contain retrieved context header, got:\n%s", plannerPrompt)
	}
	if !strings.Contains(plannerPrompt, "Use PostgreSQL — ACID compliance required") {
		t.Errorf("expected prompt to contain retrieved items, got:\n%s", plannerPrompt)
	}
}

func TestAnEmptyRetrievalLeavesThePlannerPromptUnchanged(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(retrievalTestFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	retriever := &staticRetriever{result: ""}

	orchestrator1 := &scriptedProvider{name: "coordinator", resp: []run_flow.ProviderResponse{{Output: "coord"}}}
	planner1 := &scriptedProvider{name: "planner", resp: []run_flow.ProviderResponse{{Output: "plan"}}}
	implementer1 := &scriptedProvider{name: "implementer", resp: []run_flow.ProviderResponse{{Output: "impl"}}}
	reviewer1 := &scriptedProvider{name: "reviewer", resp: []run_flow.ProviderResponse{{Output: "ok"}}}
	sink1 := newMemorySink()
	svcWithRetriever := run_flow.NewService().WithContextRetriever(retriever)
	_, err = svcWithRetriever.Run(context.Background(), run_flow.RunFlowRequest{
		Task:      "Task 1",
		FlowSpec:  spec,
		Providers: []run_flow.Provider{orchestrator1, planner1, implementer1, reviewer1},
		Sink:      sink1,
	})
	if err != nil {
		t.Fatalf("Run with empty retriever: %v", err)
	}

	orchestrator2 := &scriptedProvider{name: "coordinator", resp: []run_flow.ProviderResponse{{Output: "coord"}}}
	planner2 := &scriptedProvider{name: "planner", resp: []run_flow.ProviderResponse{{Output: "plan"}}}
	implementer2 := &scriptedProvider{name: "implementer", resp: []run_flow.ProviderResponse{{Output: "impl"}}}
	reviewer2 := &scriptedProvider{name: "reviewer", resp: []run_flow.ProviderResponse{{Output: "ok"}}}
	sink2 := newMemorySink()
	svcWithoutRetriever := run_flow.NewService()
	_, err = svcWithoutRetriever.Run(context.Background(), run_flow.RunFlowRequest{
		Task:      "Task 1",
		FlowSpec:  spec,
		Providers: []run_flow.Provider{orchestrator2, planner2, implementer2, reviewer2},
		Sink:      sink2,
	})
	if err != nil {
		t.Fatalf("Run without retriever: %v", err)
	}

	promptWithEmpty := planner1.requests[0].Prompt
	promptWithNone := planner2.requests[0].Prompt
	if promptWithEmpty != promptWithNone {
		t.Errorf("expected byte-identical prompts, got:\nWithEmpty:\n%s\nWithNone:\n%s",
			promptWithEmpty, promptWithNone)
	}
}

func TestARevisedPlanSearchesWithTheFeedback(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(retrievalTestFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	retriever := &staticRetriever{
		result: "- [memory/gotcha] bcrypt salt rounds too high",
	}

	orchestrator := &scriptedProvider{name: "coordinator", resp: []run_flow.ProviderResponse{{Output: "coord"}}}
	planner := &scriptedProvider{name: "planner", resp: []run_flow.ProviderResponse{
		{Output: "initial plan"},
		{Output: "revised plan"},
	}}
	implementer := &scriptedProvider{name: "implementer", resp: []run_flow.ProviderResponse{{Output: "impl"}}}
	reviewer := &scriptedProvider{name: "reviewer", resp: []run_flow.ProviderResponse{{Output: "ok"}}}
	providers := []run_flow.Provider{orchestrator, planner, implementer, reviewer}
	sink := newMemorySink()
	svc := run_flow.NewService().WithContextRetriever(retriever)
	ctx := context.Background()

	// Initial run
	res, err := svc.Run(ctx, run_flow.RunFlowRequest{
		Task:      "Implement login",
		FlowSpec:  spec,
		Providers: providers,
		Sink:      sink,
	})
	if err != nil {
		t.Fatalf("initial run: %v", err)
	}

	// Request changes run
	_, err = svc.Run(ctx, run_flow.RunFlowRequest{
		Task:         "Implement login",
		LineageID:    res.Lineage.ID,
		PlanDecision: "request_changes",
		PlanRevision: res.PlanRevision,
		PlanFeedback: "Make sure hashing is fast enough",
		FlowSpec:     spec,
		Providers:    providers,
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("request_changes run: %v", err)
	}

	if len(retriever.queries) < 2 {
		t.Fatalf("expected at least 2 queries, got %d", len(retriever.queries))
	}

	lastQuery := retriever.queries[len(retriever.queries)-1]
	expected := "Implement login Make sure hashing is fast enough"
	if lastQuery != expected {
		t.Errorf("expected revision query %q, got %q", expected, lastQuery)
	}
}

func TestAFailingRetrieverDoesNotFailTheFlow(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(retrievalTestFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	retriever := &staticRetriever{
		err: context.DeadlineExceeded,
	}

	orchestrator := &scriptedProvider{name: "coordinator", resp: []run_flow.ProviderResponse{{Output: "coord"}}}
	planner := &scriptedProvider{name: "planner", resp: []run_flow.ProviderResponse{{Output: "plan output"}}}
	implementer := &scriptedProvider{name: "implementer", resp: []run_flow.ProviderResponse{{Output: "impl"}}}
	reviewer := &scriptedProvider{name: "reviewer", resp: []run_flow.ProviderResponse{{Output: "ok"}}}
	providers := []run_flow.Provider{orchestrator, planner, implementer, reviewer}
	sink := newMemorySink()
	svc := run_flow.NewService().WithContextRetriever(retriever)

	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		Task:      "Task with failing retriever",
		FlowSpec:  spec,
		Providers: providers,
		Sink:      sink,
	})
	if err != nil {
		t.Fatalf("expected flow to succeed despite retriever failure, got err: %v", err)
	}
	if res.TerminalState != sdomain.StateAwaitingPlanApproval {
		t.Errorf("expected StateAwaitingPlanApproval, got %s", res.TerminalState)
	}
}
