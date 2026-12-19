package run_flow_test

import (
	"context"
	"errors"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

func isBudgetExceeded(err error) bool {
	var budget *sdomain.ErrExecutionBudgetExceeded
	return errors.As(err, &budget)
}

// TestRunStopsByTurnsBeforeTheNextStep pins ADR 0046 D6: a turn is a sealed
// step, so the cap is reached before the next call, not after it.
func TestRunStopsByTurnsBeforeTheNextStep(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatal(err)
	}
	spec.MaxTurns = 1
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "the plan"}}}
	pB, pC := &scriptedProvider{name: "b"}, &scriptedProvider{name: "c"}
	res, err := run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task", Providers: []run_flow.Provider{pA, pB, pC}, Sink: newMemorySink(),
	})
	if !isBudgetExceeded(err) || res == nil || res.TerminalState != sdomain.StateEscalated || pB.CallCount() != 0 {
		t.Fatalf("err = %v, state = %v, implementer calls = %d; want the gate before the implementer", err, res, pB.CallCount())
	}
}

// TestInitialDesignStopsBeforeTheOrchestrator pins that the design route is
// gated too: the design provider is never invoked with no budget left.
func TestInitialDesignStopsBeforeTheOrchestrator(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PANDORX_WORKTREE_DIR", t.TempDir())
	if err := initTestGitRepo(t, root); err != nil {
		t.Fatal(err)
	}
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatal(err)
	}
	spec.MaxTokens = 1 // no prompt fits
	design := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "design"}}}
	implementer, reviewer := &scriptedProvider{name: "b"}, &scriptedProvider{name: "c"}
	res, err := run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		WorkspaceDir: root, FlowSpec: spec, Task: "Quiero construir un proyecto nuevo",
		Providers: []run_flow.Provider{design, implementer, reviewer}, Sink: newMemorySink(),
	})
	if !isBudgetExceeded(err) || res == nil || res.TerminalState != sdomain.StateEscalated || design.CallCount() != 0 {
		t.Fatalf("err = %v, state = %v, design calls = %d; want the gate before the orchestrator", err, res, design.CallCount())
	}
}

// TestPlanResumeStopsBeforeThePlanner pins the plan-resume route: a revision
// requested with no turns left never reaches the planner.
func TestPlanResumeStopsBeforeThePlanner(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(plannerFlowYAML))
	if err != nil {
		t.Fatal(err)
	}
	spec.MaxTurns = 2 // the orchestrator and the first plan
	orchestrator := &scriptedProvider{name: "coordinator", resp: []run_flow.ProviderResponse{{Output: "coordination"}}}
	planner := &scriptedProvider{name: "planner", resp: []run_flow.ProviderResponse{{Output: "plan 1"}, {Output: "plan 2"}}}
	implementer, reviewer := &scriptedProvider{name: "implementer"}, &scriptedProvider{name: "reviewer"}
	providers := []run_flow.Provider{orchestrator, planner, implementer, reviewer}
	sink, svc := newMemorySink(), run_flow.NewService()
	pending, err := svc.Run(context.Background(), run_flow.RunFlowRequest{FlowSpec: spec, Task: "feature", Providers: providers, Sink: sink})
	if err != nil || !pending.AwaitingPlanApproval {
		t.Fatalf("pending = %+v, err = %v", pending, err)
	}
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "feature", LineageID: pending.Lineage.ID, PlanDecision: "request_changes",
		PlanRevision: 1, PlanFeedback: "revise", Providers: providers, Sink: sink,
	})
	if !isBudgetExceeded(err) || res == nil || res.TerminalState != sdomain.StateEscalated || planner.CallCount() != 1 {
		t.Fatalf("err = %v, state = %v, planner calls = %d; want only the first plan", err, res, planner.CallCount())
	}
}

// TestCorrectionStopsByTurns pins the correction route: the loop is cut by the
// turn cap even when the changed lines do not advance.
func TestCorrectionStopsByTurns(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(indepDiffYAML))
	if err != nil {
		t.Fatal(err)
	}
	spec.MaxTurns = 6 // the orchestrator, the work and the four lenses
	pA, pB := &indepDiffProvider{name: "a"}, &indepDiffProvider{name: "b"}
	pC := &indepDiffProvider{name: "c", alwaysMajor: true}
	res, err := run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task", Providers: []run_flow.Provider{pA, pB, pC}, Sink: newMemorySink(),
	})
	if !isBudgetExceeded(err) || res == nil || res.TerminalState != sdomain.StateEscalated || pB.workCalls != 1 {
		t.Fatalf("err = %v, state = %v, work calls = %d; want the turn cap to stop the correction escalated", err, res, pB.workCalls)
	}
}

// TestDelegatedRetryEnforcesTheSeededLedger pins ADR 0046 D1/D2: the next
// attempt continues the ledger of the Job instead of resetting it, so the
// turns already spent stop it before the worker is invoked.
func TestDelegatedRetryEnforcesTheSeededLedger(t *testing.T) {
	work := "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nwork"
	empty := run_flow.ProviderResponse{Output: "[]"}
	blanks := []run_flow.ProviderResponse{empty, empty, empty, empty, empty}
	sink, materializer := newMemorySink(), &delegatedMaterializer{}
	first, err := run_flow.NewService().RunDelegated(context.Background(), delegatedRequest(
		&scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: work}}},
		&scriptedProvider{name: "mock", resp: blanks}, sink, materializer))
	if err != nil || first.TerminalState != sdomain.StateApproved {
		t.Fatalf("first attempt = %+v, err = %v", first, err)
	}
	seed := make([]sdomain.ExecutionEntry, 0, len(first.Lineage.StepsList()))
	for _, step := range first.Lineage.StepsList() {
		if step.EstimatedTokens == 0 {
			t.Fatalf("step %s was sealed without the own estimate", step.StepID)
		}
		seed = append(seed, sdomain.ExecutionEntry{StepID: step.StepID, EstimatedTokens: step.EstimatedTokens, CostUSD: step.CostUSD, CostMeasured: true})
	}

	worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: work}}}
	retry := delegatedRequest(worker, &scriptedProvider{name: "mock"}, sink, materializer)
	retry.ExecutionBudget = sdomain.ExecutionBudget{MaxTurns: len(seed)}
	retry.ExecutionSeed = seed
	if res, err := run_flow.NewService().RunDelegated(context.Background(), retry); !isBudgetExceeded(err) || res == nil || res.TerminalState != sdomain.StateEscalated || worker.CallCount() != 0 {
		t.Fatalf("err = %v, state = %v, worker calls = %d; want the seeded ledger to stop the retry escalated", err, res, worker.CallCount())
	}
}
