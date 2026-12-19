package run_flow_test

import (
	"context"
	"errors"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

func runWithWindows(t *testing.T, spec *orchestration.FlowSpec, providers ...run_flow.Provider) (*run_flow.RunFlowResult, error) {
	t.Helper()
	return run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task", Providers: providers, Sink: newMemorySink(),
		ModelContextWindows: map[string]int{"opus-4": 200000, "sonnet-4": 128000, "haiku-4": 64000},
	})
}

// TestRunFlowResolvesTheWindowOfEachRoleModel pins ADR 0045 D5.
func TestRunFlowResolvesTheWindowOfEachRoleModel(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	empty := run_flow.ProviderResponse{Output: "lens output"}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "the plan"}}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{{
		Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nthe code", TokensIn: 77,
	}}}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{empty, empty, empty, empty}}
	if _, err := runWithWindows(t, spec, pA, pB, pC); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := pB.requests[0].ContextPackage.Window.MaxTokens; got != 128000 {
		t.Fatalf("implementer window = %d, want 128000", got)
	}
	if got := pC.requests[0].ContextPackage.Window.MaxTokens; got != 64000 {
		t.Fatalf("reviewer window = %d, want 64000", got)
	}
}

// TestRunFlowTokenBudgetGateRunsBeforeEveryStep pins S7.
func TestRunFlowTokenBudgetGateRunsBeforeEveryStep(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	spec.MaxTokens = 5
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "the plan", TokensIn: 10}}}
	pB := &scriptedProvider{name: "b"}
	_, err = runWithWindows(t, spec, pA, pB)
	var budget *sdomain.ErrExecutionBudgetExceeded
	if !errors.As(err, &budget) {
		t.Fatalf("err = %v, want ErrExecutionBudgetExceeded", err)
	}
	if pB.CallCount() != 0 {
		t.Fatalf("implementer ran %d times after the budget was exceeded", pB.CallCount())
	}
}
