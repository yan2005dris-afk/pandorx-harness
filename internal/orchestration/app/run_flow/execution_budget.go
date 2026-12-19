package run_flow

import (
	contextmgmt "github.com/yan2005dris-afk/pandorx/internal/context_mgmt/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/gates"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// checkExecutionBudget is the single gate before a provider call: every route
// invokes through a step function that calls it. The ledger is the one of the
// execution, the durable seed of the Job plus this lineage's steps (D2/D4).
func (s *Service) checkExecutionBudget(req RunFlowRequest, lineage *orchestration.Lineage, prompt string) error {
	if req.FlowSpec == nil {
		return nil
	}
	budget := sdomain.ExecutionBudget{
		MaxTokens:  req.FlowSpec.MaxTokens,
		MaxCostUSD: req.FlowSpec.MaxCostUSD,
		MaxTurns:   req.FlowSpec.MaxTurns,
	}
	if budget.IsZero() {
		return nil
	}
	var steps []*orchestration.StepRecord
	if lineage != nil {
		steps = lineage.StepsList()
	}
	estimate := contextmgmt.NewHeuristicCounter().CountTokens(prompt)
	return gates.EvaluateExecutionBudget(steps, req.executionSeed, budget, estimate)
}
