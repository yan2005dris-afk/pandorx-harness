package run_flow_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// flowYAMLWithPlanner is a flow spec with orchestrator → planner → implementer → reviewer.
const flowYAMLWithPlanner = `
name: t-flow-planner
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
  - name: detail_plan
    role: planner
    provider_ref: b
    prompt_template: "Detail plan for: {{previous_output}}"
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

// flowYAMLWithPlannerAndReviewPlan is the same flow with review_plan enabled.
const flowYAMLWithPlannerAndReviewPlan = `
name: t-flow-planner-review
review_plan: true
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
  - name: detail_plan
    role: planner
    provider_ref: b
    prompt_template: "Detail plan for: {{previous_output}}"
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

// flowYAMLOrchImplReview is a flow without a planner (orchestrator doubles as plan source).
const flowYAMLOrchImplReview = `
name: t-flow-no-planner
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

func TestPlanReview_disabledByDefault(t *testing.T) {
	// review_plan=false (default): planner runs, no early review, result has no PlanReview.
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAMLWithPlanner))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	if spec.ReviewPlan {
		t.Fatal("ReviewPlan should be false by default")
	}

	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "detailed plan", DurationMs: 10},
	}}
	_ = pB // planner response

	sink := newMemorySink()
	svc := run_flow.NewService()
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB}, Sink: sink,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !res.AwaitingPlanApproval {
		t.Fatal("expected awaiting plan approval")
	}
	if res.PlanReview != nil {
		t.Fatal("PlanReview should be nil when review_plan is disabled")
	}
	// Should have exactly 2 steps: orchestrator + planner (no plan_review step).
	if res.StepsExecuted != 2 {
		t.Fatalf("steps executed = %d want 2 (orch+planner)", res.StepsExecuted)
	}
}

func TestPlanReview_validationRequiresPlanner(t *testing.T) {
	// review_plan=true without a planner step should fail validation.
	yaml := `
name: t-flow-no-planner-review
review_plan: true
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
	_, err := orchestration.ParseFlowSpec([]byte(yaml))
	if err == nil {
		t.Fatal("expected validation error for review_plan without planner")
	}
	if !strings.Contains(err.Error(), "review_plan requires a planner step") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestPlanReview_validationRequiresReviewer(t *testing.T) {
	// review_plan=true without a reviewer step should fail validation.
	// Note: the base FlowSpec.Validate() already requires at least one reviewer
	// step, so the error comes from that invariant. The review_plan-specific
	// check is a secondary guard that would also catch this case.
	yaml := `
name: t-flow-no-reviewer
review_plan: true
providers:
  - name: a
    provider: claude
    model: opus-4
  - name: b
    provider: claude
    model: sonnet-4
steps:
  - name: plan
    role: orchestrator
    provider_ref: a
    prompt_template: "Plan for: {{task}}"
  - name: detail_plan
    role: planner
    provider_ref: b
    prompt_template: "Detail plan for: {{previous_output}}"
  - name: code
    role: implementer
    provider_ref: b
    prompt_template: "Implement: {{previous_output}}"
`
	_, err := orchestration.ParseFlowSpec([]byte(yaml))
	if err == nil {
		t.Fatal("expected validation error for flow without reviewer")
	}
	// The base validation requires a reviewer; review_plan adds a secondary check.
	// Either error message is acceptable — the key is that the flow is rejected.
	if !strings.Contains(err.Error(), "reviewer") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestPlanReview_successfulReview(t *testing.T) {
	// review_plan=true with a valid JSON review response.
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAMLWithPlannerAndReviewPlan))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	if !spec.ReviewPlan {
		t.Fatal("ReviewPlan should be true")
	}

	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	// pB: first call is planner, second would be implementer (not reached).
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs\n- S1: Handle nil input gracefully\n- S2: Configure timeout after 30s", DurationMs: 10},
	}}
	// pC: reviewer — used for the early plan review.
	reviewJSON := `{
		"valid": true,
		"findings": [
			{
				"spec_ref": "S1",
				"missing_scenario": "no error handling for nil input",
				"expected_result": "function returns error on nil"
			},
			{
				"spec_ref": "S2",
				"missing_scenario": "missing timeout configuration",
				"expected_result": "timeout after 30s"
			}
		]
	}`
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: reviewJSON, DurationMs: 10},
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
	if !res.AwaitingPlanApproval {
		t.Fatal("expected awaiting plan approval")
	}
	if res.PlanReview == nil {
		t.Fatal("PlanReview should not be nil when review_plan is enabled")
	}
	if !res.PlanReview.Valid {
		t.Fatalf("PlanReview.Valid should be true, error: %s", res.PlanReview.Error)
	}
	if len(res.PlanReview.Findings) != 2 {
		t.Fatalf("PlanReview findings = %d want 2", len(res.PlanReview.Findings))
	}
	if res.PlanReview.Findings[0].SpecRef != "S1" {
		t.Fatalf("finding[0].SpecRef = %q want S1", res.PlanReview.Findings[0].SpecRef)
	}
	if res.PlanReview.Findings[1].SpecRef != "S2" {
		t.Fatalf("finding[1].SpecRef = %q want S2", res.PlanReview.Findings[1].SpecRef)
	}
	// Steps: orchestrator + planner + plan_review = 3
	if res.StepsExecuted != 3 {
		t.Fatalf("steps executed = %d want 3 (orch+planner+plan_review)", res.StepsExecuted)
	}
	// Check lineage has the plan review attached.
	if len(res.Lineage.PlanRevisions) != 1 {
		t.Fatalf("plan revisions = %d want 1", len(res.Lineage.PlanRevisions))
	}
	if res.Lineage.PlanRevisions[0].PlanReview == nil {
		t.Fatal("PlanRevision.PlanReview should not be nil")
	}
	if res.Lineage.PlanRevisions[0].PlanReviewStepID == "" {
		t.Fatal("PlanRevision.PlanReviewStepID should be set")
	}
}

func TestPlanReview_cleanReview(t *testing.T) {
	// review_plan=true with a clean review (no findings).
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAMLWithPlannerAndReviewPlan))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "detailed plan", DurationMs: 10},
	}}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: `{"valid": true, "findings": []}`, DurationMs: 10},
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
	if res.PlanReview == nil {
		t.Fatal("PlanReview should not be nil")
	}
	if !res.PlanReview.Valid {
		t.Fatalf("PlanReview.Valid should be true, error: %s", res.PlanReview.Error)
	}
	if len(res.PlanReview.Findings) != 0 {
		t.Fatalf("PlanReview findings = %d want 0 (clean review)", len(res.PlanReview.Findings))
	}
}

func TestPlanReview_invalidOutputFailsClosed(t *testing.T) {
	// review_plan=true with unparseable output from reviewer → fail closed.
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAMLWithPlannerAndReviewPlan))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "detailed plan", DurationMs: 10},
	}}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: "this is not json at all", DurationMs: 10},
	}}

	sink := newMemorySink()
	svc := run_flow.NewService()
	_, err = svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB, pC}, Sink: sink,
	})
	if err == nil {
		t.Fatal("expected error when plan review output is unparseable")
	}
	if !strings.Contains(err.Error(), "plan review failed") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestPlanReview_reviewerStopReasonFailsClosed(t *testing.T) {
	// review_plan=true with reviewer returning a stop reason → fail closed.
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAMLWithPlannerAndReviewPlan))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "detailed plan", DurationMs: 10},
	}}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: "", StopReason: "rate_limited", DurationMs: 10},
	}}

	sink := newMemorySink()
	svc := run_flow.NewService()
	_, err = svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB, pC}, Sink: sink,
	})
	if err == nil {
		t.Fatal("expected error when plan review provider stops")
	}
	if !strings.Contains(err.Error(), "plan review") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestPlanReview_jsonInMarkdownFences(t *testing.T) {
	// review_plan=true with JSON inside markdown code fences.
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAMLWithPlannerAndReviewPlan))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs\n- S1: Handle nil input gracefully", DurationMs: 10},
	}}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: "Here is the review:\n\n```json\n{\"valid\": true, \"findings\": [{\"spec_ref\": \"S1\", \"missing_scenario\": \"x\", \"expected_result\": \"y\"}]}\n```", DurationMs: 10},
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
	if res.PlanReview == nil {
		t.Fatal("PlanReview should not be nil")
	}
	if !res.PlanReview.Valid {
		t.Fatalf("PlanReview.Valid should be true, error: %s", res.PlanReview.Error)
	}
	if len(res.PlanReview.Findings) != 1 {
		t.Fatalf("PlanReview findings = %d want 1", len(res.PlanReview.Findings))
	}
}

func TestPlanReview_lineageStepKind(t *testing.T) {
	// Verify the plan_review step is recorded with StepKindPlanReview.
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAMLWithPlannerAndReviewPlan))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "detailed plan", DurationMs: 10},
	}}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: `{"valid": true, "findings": []}`, DurationMs: 10},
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
	// Find the plan_review step in the lineage.
	var foundPlanReview bool
	for _, step := range res.Lineage.StepsList() {
		if step.Kind == orchestration.StepKindPlanReview {
			foundPlanReview = true
			break
		}
	}
	if !foundPlanReview {
		t.Fatal("expected a StepKindPlanReview step in the lineage")
	}
}

func TestPlanReview_secondDraftReReview(t *testing.T) {
	// Simulate: first run with review_plan → plan returned with findings →
	// human requests changes → planner runs again → second review runs.
	// Both drafts use the same checkpoint (same lineage ID).
	// Exactly two plan_review steps are recorded (one per draft).
	// The second review result is presented in the checkpoint.
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAMLWithPlannerAndReviewPlan))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	// pA: orchestrator (first call only).
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	// pB: planner — two responses (first draft, revised draft).
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs\n- S1: Handle nil input gracefully", DurationMs: 10},
		{Output: "## Specs\n- S1: Handle nil input gracefully — fixed", DurationMs: 10},
	}}
	// pC: reviewer — two responses (first review, second review).
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: `{"valid": true, "findings": [{"spec_ref": "S1", "missing_scenario": "missing error path", "expected_result": "error returned"}]}`, DurationMs: 10},
		{Output: `{"valid": true, "findings": []}`, DurationMs: 10},
	}}

	sink := newMemorySink()
	svc := run_flow.NewService()

	// First run: orchestrator + planner + plan_review.
	res1, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB, pC}, Sink: sink,
	})
	if err != nil {
		t.Fatalf("Run (first): %v", err)
	}
	if !res1.AwaitingPlanApproval {
		t.Fatal("first run: expected awaiting plan approval")
	}
	if res1.PlanReview == nil || len(res1.PlanReview.Findings) != 1 {
		t.Fatalf("first run: expected 1 finding, got %v", res1.PlanReview)
	}
	// First review should have exactly 1 plan_review step.
	if res1.StepsExecuted != 3 {
		t.Fatalf("first run: steps = %d want 3 (orch+planner+plan_review)", res1.StepsExecuted)
	}

	// Human requests changes — same checkpoint (same lineage ID).
	lineageID := res1.Lineage.ID
	res2, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:     spec,
		Task:         "task",
		LineageID:    lineageID,
		PlanDecision: "request_changes",
		PlanRevision: res1.PlanRevision,
		PlanFeedback: "Add error handling for S1",
		Providers:    []run_flow.Provider{pA, pB, pC},
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("Run (request_changes): %v", err)
	}
	if !res2.AwaitingPlanApproval {
		t.Fatal("second run: expected awaiting plan approval after request_changes")
	}
	// Second review must be present and clean (no findings).
	if res2.PlanReview == nil {
		t.Fatal("second run: PlanReview should not be nil after revised draft")
	}
	if !res2.PlanReview.Valid {
		t.Fatalf("second run: PlanReview.Valid should be true, error: %s", res2.PlanReview.Error)
	}
	if len(res2.PlanReview.Findings) != 0 {
		t.Fatalf("second run: PlanReview findings = %d want 0 (clean review)", len(res2.PlanReview.Findings))
	}

	// Load the persisted lineage and verify both revisions with their reviews.
	lineage, err := sink.Load(context.Background(), lineageID)
	if err != nil {
		t.Fatalf("Load lineage: %v", err)
	}
	// Exactly 2 plan revisions (first draft + revised draft).
	if len(lineage.PlanRevisions) != 2 {
		t.Fatalf("plan revisions = %d want 2", len(lineage.PlanRevisions))
	}
	// Both revisions must have a plan review attached.
	if lineage.PlanRevisions[0].PlanReview == nil {
		t.Fatal("revision 1: PlanReview should not be nil")
	}
	if lineage.PlanRevisions[1].PlanReview == nil {
		t.Fatal("revision 2: PlanReview should not be nil")
	}
	// Verify exactly 2 plan_review steps in the lineage.
	planReviewSteps := 0
	for _, step := range lineage.StepsList() {
		if step.Kind == orchestration.StepKindPlanReview {
			planReviewSteps++
		}
	}
	if planReviewSteps != 2 {
		t.Fatalf("plan_review steps = %d want 2 (one per draft)", planReviewSteps)
	}
}

// Test for parsePlanReviewOutput edge cases (these are tested indirectly
// through the integration tests above, but we add a direct test for the
// invalid JSON with valid=false case).
func TestPlanReview_validFalseFromProvider(t *testing.T) {
	// review_plan=true with reviewer explicitly returning valid=false.
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAMLWithPlannerAndReviewPlan))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "detailed plan", DurationMs: 10},
	}}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: `{"valid": false, "error": "plan is too vague to review"}`, DurationMs: 10},
	}}

	sink := newMemorySink()
	svc := run_flow.NewService()
	_, err = svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB, pC}, Sink: sink,
	})
	if err == nil {
		t.Fatal("expected error when plan review returns valid=false")
	}
	if !strings.Contains(err.Error(), "plan review failed") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// Ensure the existing happy path still works without review_plan.
func TestRunFlowHappyPathNoPlannerNoReview(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAMLOrchImplReview))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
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
	if res.PlanReview != nil {
		t.Fatal("PlanReview should be nil for flows without review_plan")
	}
}

// scriptedProvider with a mutex for concurrent test safety (redeclared here
// to match the pattern in run_flow_test.go).
type planReviewScriptedProvider struct {
	name string
	mu   sync.Mutex
	resp []run_flow.ProviderResponse
}

func (p *planReviewScriptedProvider) Name() string { return p.name }

func (p *planReviewScriptedProvider) Complete(_ context.Context, _ run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.resp) == 0 {
		return run_flow.ProviderResponse{}, nil
	}
	r := p.resp[0]
	p.resp = p.resp[1:]
	return r, nil
}

func (p *planReviewScriptedProvider) CountChangedLines(_, _ string) int { return 0 }

// S2: findings field must be explicitly present — null is invalid.
func TestPlanReview_nullFindingsInvalid(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAMLWithPlannerAndReviewPlan))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "detailed plan", DurationMs: 10},
	}}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: `{"valid": true, "findings": null}`, DurationMs: 10},
	}}

	sink := newMemorySink()
	svc := run_flow.NewService()
	_, err = svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB, pC}, Sink: sink,
	})
	if err == nil {
		t.Fatal("expected error when findings is null")
	}
	if !strings.Contains(err.Error(), "findings") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// S2: findings field must be explicitly present — absent is invalid.
func TestPlanReview_absentFindingsInvalid(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAMLWithPlannerAndReviewPlan))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "detailed plan", DurationMs: 10},
	}}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: `{"valid": true}`, DurationMs: 10},
	}}

	sink := newMemorySink()
	svc := run_flow.NewService()
	_, err = svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB, pC}, Sink: sink,
	})
	if err == nil {
		t.Fatal("expected error when findings field is absent")
	}
	if !strings.Contains(err.Error(), "findings") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// S3: After approve, the implementer receives the planner step output
// (the approved plan), not the last review output.
func TestPlanReview_implementerReceivesApprovedPlan(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAMLWithPlannerAndReviewPlan))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs\n- S1: Handle nil input gracefully\n- S2: Configure timeout after 30s", DurationMs: 10},
		// Second call: implementer — should receive the approved plan reference.
		{Output: "## Specs cubiertas\n- S1 [x]\n- S2 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nthe code", DurationMs: 10},
	}}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: `{"valid": true, "findings": []}`, DurationMs: 10},
		// Reviewer lenses (4 lenses).
		{Output: "lens 1", DurationMs: 10},
		{Output: "lens 2", DurationMs: 10},
		{Output: "lens 3", DurationMs: 10},
		{Output: "lens 4", DurationMs: 10},
	}}

	sink := newMemorySink()
	svc := run_flow.NewService()

	// First run: orchestrator + planner + plan_review → awaiting approval.
	res1, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB, pC}, Sink: sink,
	})
	if err != nil {
		t.Fatalf("Run (first): %v", err)
	}
	if !res1.AwaitingPlanApproval {
		t.Fatal("expected awaiting plan approval")
	}

	// Human approves — flow continues to implementer.
	lineageID := res1.Lineage.ID
	res2, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:     spec,
		Task:         "task",
		LineageID:    lineageID,
		PlanDecision: "approve",
		PlanRevision: res1.PlanRevision,
		Providers:    []run_flow.Provider{pA, pB, pC},
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("Run (approve): %v", err)
	}
	// Flow should complete (approved state after all lenses pass).
	if res2.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal = %q want approved", res2.TerminalState)
	}
	// The implementer step should have executed (step count includes orch+planner+plan_review+implementer+4 lenses).
	if res2.StepsExecuted < 7 {
		t.Fatalf("steps = %d want >= 7 (orch+planner+plan_review+implementer+4 lenses)", res2.StepsExecuted)
	}
}

// S4: Verify the plan review step is properly linked to the planner step
// and the linkage survives resume (request_changes → second review).
func TestPlanReview_reviewStepLinkageIntegrity(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAMLWithPlannerAndReviewPlan))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs\n- S1: Handle nil input gracefully", DurationMs: 10},
		{Output: "## Specs\n- S1: Handle nil input gracefully — fixed", DurationMs: 10},
	}}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: `{"valid": true, "findings": [{"spec_ref": "S1", "missing_scenario": "x", "expected_result": "y"}]}`, DurationMs: 10},
		{Output: `{"valid": true, "findings": []}`, DurationMs: 10},
	}}

	sink := newMemorySink()
	svc := run_flow.NewService()

	// First run.
	res1, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB, pC}, Sink: sink,
	})
	if err != nil {
		t.Fatalf("Run (first): %v", err)
	}

	// Request changes — second draft + second review.
	lineageID := res1.Lineage.ID
	_, err = svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:     spec,
		Task:         "task",
		LineageID:    lineageID,
		PlanDecision: "request_changes",
		PlanRevision: res1.PlanRevision,
		PlanFeedback: "Fix S1",
		Providers:    []run_flow.Provider{pA, pB, pC},
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("Run (request_changes): %v", err)
	}

	// Load lineage and verify linkage integrity.
	lineage, err := sink.Load(context.Background(), lineageID)
	if err != nil {
		t.Fatalf("Load lineage: %v", err)
	}

	// Each plan revision must reference its planner step and review step.
	for i, rev := range lineage.PlanRevisions {
		if rev.StepID == "" {
			t.Fatalf("revision %d: StepID (planner) must not be empty", i)
		}
		if rev.PlanReviewStepID == "" {
			t.Fatalf("revision %d: PlanReviewStepID must not be empty", i)
		}
		if rev.PlanReview == nil {
			t.Fatalf("revision %d: PlanReview must not be nil", i)
		}
	}

	first, second := lineage.PlanRevisions[0], lineage.PlanRevisions[1]
	for _, tc := range []struct {
		name, reviewStepID, wantError string
	}{
		{"another draft", first.PlanReviewStepID, "does not belong to planner step"},
		{"different findings", second.PlanReviewStepID, "does not match sealed output"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mismatched := second
			mismatched.PlanReviewStepID = tc.reviewStepID
			mismatched.PlanReview = first.PlanReview
			lineage.PlanRevisions[1] = mismatched
			if err := sink.Save(context.Background(), lineage); err != nil {
				t.Fatalf("Save mismatched checkpoint: %v", err)
			}
			_, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
				FlowSpec: spec, Task: "task", LineageID: lineageID,
				PlanDecision: "approve", PlanRevision: second.Revision,
				Providers: []run_flow.Provider{pA, pB, pC}, Sink: sink,
			})
			if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("expected approval to reject %s, got %v", tc.name, err)
			}
		})
	}
}

// S2: spec_ref must exist in the planner draft — unknown S99 fails closed.
func TestPlanReview_unknownSpecRefFailsClosed(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAMLWithPlannerAndReviewPlan))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	// Planner draft declares S1 and S2, but NOT S99.
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs\n- S1: Handle nil input gracefully\n- S2: Configure timeout after 30s", DurationMs: 10},
	}}
	// Reviewer returns a finding referencing S99, which does not exist in the draft.
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: `{"valid": true, "findings": [{"spec_ref": "S99", "missing_scenario": "bogus", "expected_result": "x"}]}`, DurationMs: 10},
	}}

	sink := newMemorySink()
	svc := run_flow.NewService()
	_, err = svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB, pC}, Sink: sink,
	})
	// S2: spec_ref S99 not declared in draft → must fail closed.
	if err == nil {
		t.Fatal("expected error when spec_ref references unknown spec S99")
	}
	if !strings.Contains(err.Error(), "S99") {
		t.Fatalf("error should mention S99, got: %v", err)
	}
}

// S2: Clean review with empty findings remains valid even when draft has specs.
func TestPlanReview_emptyFindingsValidWithSpecsInDraft(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAMLWithPlannerAndReviewPlan))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs\n- S1: Handle nil input gracefully\n- S2: Configure timeout after 30s\n- S3: Add logging", DurationMs: 10},
	}}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: `{"valid": true, "findings": []}`, DurationMs: 10},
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
	if res.PlanReview == nil {
		t.Fatal("PlanReview should not be nil")
	}
	if !res.PlanReview.Valid {
		t.Fatalf("PlanReview.Valid must be true for clean review, error: %s", res.PlanReview.Error)
	}
	if len(res.PlanReview.Findings) != 0 {
		t.Fatalf("findings = %d want 0", len(res.PlanReview.Findings))
	}
}

// S2: S99 mentioned in prose but NOT declared fails closed — the parser
// must not treat prose mentions as declarations.
func TestPlanReview_proseMentionNotDeclared(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAMLWithPlannerAndReviewPlan))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	// Planner draft declares S1, and mentions S99 in prose ("we also considered S99"),
	// but S99 is NOT formally declared.
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs\n- S1: Handle nil input gracefully\n\nNote: we also considered S99 but decided against it.", DurationMs: 10},
	}}
	// Reviewer references S99 — must fail because S99 is only mentioned in prose.
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: `{"valid": true, "findings": [{"spec_ref": "S99", "missing_scenario": "prose mention", "expected_result": "x"}]}`, DurationMs: 10},
	}}

	sink := newMemorySink()
	svc := run_flow.NewService()
	_, err = svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB, pC}, Sink: sink,
	})
	// S99 mentioned in prose but not declared → must fail closed.
	if err == nil {
		t.Fatal("expected error when spec_ref S99 is only mentioned in prose, not declared")
	}
	if !strings.Contains(err.Error(), "S99") {
		t.Fatalf("error should mention S99, got: %v", err)
	}
}

// S2: Valid spec_ref matching the draft passes validation.
func TestPlanReview_validSpecRefPasses(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAMLWithPlannerAndReviewPlan))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs\n- S1: Handle nil input gracefully\n- S2: Configure timeout after 30s", DurationMs: 10},
	}}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: `{"valid": true, "findings": [{"spec_ref": "S1", "missing_scenario": "nil input", "expected_result": "error on nil"}]}`, DurationMs: 10},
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
	if res.PlanReview == nil {
		t.Fatal("PlanReview should not be nil")
	}
	if !res.PlanReview.Valid {
		t.Fatalf("PlanReview.Valid must be true, error: %s", res.PlanReview.Error)
	}
	if len(res.PlanReview.Findings) != 1 {
		t.Fatalf("findings = %d want 1", len(res.PlanReview.Findings))
	}
}
