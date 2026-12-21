package runner

import (
	"errors"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
	"github.com/yan2005dris-afk/pandorx/internal/state"
	"github.com/yan2005dris-afk/pandorx/internal/verifier"
)

// executionBudgetOf projects the declared limits of a flow.
func executionBudgetOf(spec *orchestration.FlowSpec) state.ExecutionBudget {
	if spec == nil {
		return state.ExecutionBudget{}
	}
	return state.ExecutionBudget{MaxTokens: spec.MaxTokens, MaxCostUSD: spec.MaxCostUSD, MaxTurns: spec.MaxTurns}
}

// checkExecutionBudget is the single gate before a provider call: every route
// invokes through a step function that calls it. The ledger is the one of the
// execution, the durable seed of the Job plus this lineage's steps (D2/D4).
func (s *RunFlowService) checkExecutionBudget(req RunFlowRequest, lineage *orchestration.Lineage, prompt string) error {
	budget := executionBudgetOf(req.FlowSpec)
	if lineage != nil {
		budget = budget.MostRestrictive(lineage.ExecutionBudgetInForce())
	}
	if budget.IsZero() {
		return nil
	}
	var steps []*orchestration.StepRecord
	if lineage != nil {
		steps = lineage.StepsList()
	}
	estimate := state.NewHeuristicCounter().CountTokens(prompt)
	return verifier.EvaluateExecutionBudget(steps, req.executionSeed, budget, estimate)
}

// isBudgetExceeded reports the typed exhaustion in an error chain.
func isBudgetExceeded(err error) bool {
	var exceeded *state.ErrExecutionBudgetExceeded
	return errors.As(err, &exceeded)
}

// sealBudgetExceeded closes a lineage in the one terminal state of an
// exhausted execution budget: escalated, with the work preserved. It falls
// back to invalidated only if the state machine refuses the transition,
// because a non-terminal lineage would lose the durable outcome (D5).
func sealBudgetExceeded(lineage *orchestration.Lineage) {
	if lineage == nil || lineage.State == state.StateEscalated {
		return
	}
	if err := lineage.Transition(state.StateEscalated); err != nil {
		_ = lineage.Transition(state.StateInvalidated)
	}
}
