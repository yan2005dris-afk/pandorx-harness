package runner_test

import (
	"context"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
	"github.com/yan2005dris-afk/pandorx/internal/state"
	"testing"
)

func TestRunFlowDirectFulfillmentOnlyOrchestrator(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatal(err)
	}
	pA := &scriptedProvider{name: "a", resp: []runner.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	pB := &scriptedProvider{name: "b", resp: []runner.ProviderResponse{
		{Output: "unused code", DurationMs: 10},
	}}
	empty := runner.ProviderResponse{Output: "lens output", DurationMs: 10}
	pC := &scriptedProvider{name: "c", resp: []runner.ProviderResponse{
		empty, empty, empty, empty,
	}}

	sink := newMemorySink()
	svc := runner.NewRunFlowService()
	res, err := svc.Run(context.Background(), runner.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers:         []runner.Provider{pA, pB, pC},
		Sink:              sink,
		DirectFulfillment: true,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.TerminalState != state.StateApproved {
		t.Fatalf("terminal = %q want approved (direct seals as approved)", res.TerminalState)
	}
	if res.StepsExecuted != 1 {
		t.Fatalf("steps executed = %d want 1 (only orchestrator)", res.StepsExecuted)
	}
	if pB.CallCount() != 0 {
		t.Fatalf("implementer called %d times in direct mode, want 0", pB.CallCount())
	}
	if pC.CallCount() != 0 {
		t.Fatalf("reviewer called %d times in direct mode, want 0", pC.CallCount())
	}
	if got := res.Lineage.StepsList(); len(got) != 1 || got[0].Kind != orchestration.StepKindOrchestrator {
		t.Fatalf("expected single orchestrator step, got %d steps: %+v", len(got), got)
	}
	if err := res.Receipt.Validate(); err != nil {
		t.Fatalf("Receipt.Validate: %v", err)
	}
}

func TestRunFlowDirectFulfillmentRegistersNoLenses(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatal(err)
	}
	pA := &scriptedProvider{name: "a", resp: []runner.ProviderResponse{{Output: "plan"}}}
	pB := &scriptedProvider{name: "b", resp: []runner.ProviderResponse{{Output: "code"}}}
	empty := runner.ProviderResponse{Output: "lens"}
	pC := &scriptedProvider{name: "c", resp: []runner.ProviderResponse{empty, empty, empty, empty}}

	sink := newMemorySink()
	svc := runner.NewRunFlowService()
	res, err := svc.Run(context.Background(), runner.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers:         []runner.Provider{pA, pB, pC},
		Sink:              sink,
		DirectFulfillment: true,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := len(res.Receipt.SelectedLenses); got != 0 {
		t.Fatalf("SelectedLenses=%d, want 0 (no reviewer ran)", got)
	}
}

func TestRunFlowDirectFulfillmentPreservesOrchestratorOutput(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatal(err)
	}
	const want = "specific plan content for direct mode"
	pA := &scriptedProvider{name: "a", resp: []runner.ProviderResponse{{Output: want}}}
	pB := &scriptedProvider{name: "b", resp: []runner.ProviderResponse{{Output: "ignored"}}}
	empty := runner.ProviderResponse{Output: "ignored"}
	pC := &scriptedProvider{name: "c", resp: []runner.ProviderResponse{empty, empty, empty, empty}}

	sink := newMemorySink()
	svc := runner.NewRunFlowService()
	res, err := svc.Run(context.Background(), runner.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers:         []runner.Provider{pA, pB, pC},
		Sink:              sink,
		DirectFulfillment: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Lineage.Last() == nil || res.Lineage.Last().Output != want {
		t.Fatalf("orchestrator output not preserved: %+v", res.Lineage.Last())
	}
}
