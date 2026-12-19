package gates

import (
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// EvaluateExecutionBudget gates one provider call against the single
// execution ledger: the durable seed and the lineage's sealed steps, counted
// once per step id. It refuses the call when a limit is exhausted or the next
// prompt does not fit. Zero disables a limit; unknown consumption never blocks
// by itself (the known lower bound is enforced and marked unverified)
// (ADR 0046 D2/D3/D4).
func EvaluateExecutionBudget(steps []*orchestration.StepRecord, seed []sdomain.ExecutionEntry, budget sdomain.ExecutionBudget, nextEstimate int) error {
	if budget.IsZero() {
		return nil
	}
	return EvaluateExecutionUsage(ExecutionUsageOf(steps, seed), budget, nextEstimate)
}

// ExecutionUsageOf folds the durable seed and the loaded lineage into one
// ledger, counting a step present in both once by its step id (ADR 0046 D2).
func ExecutionUsageOf(steps []*orchestration.StepRecord, seed []sdomain.ExecutionEntry) sdomain.ExecutionUsage {
	seen := make(map[string]struct{}, len(seed)+len(steps))
	entries := make([]sdomain.ExecutionEntry, 0, len(seed)+len(steps))
	appendEntry := func(entry sdomain.ExecutionEntry) {
		if entry.StepID != "" {
			if _, ok := seen[entry.StepID]; ok {
				return
			}
			seen[entry.StepID] = struct{}{}
		}
		entries = append(entries, entry)
	}
	for _, entry := range seed {
		appendEntry(entry)
	}
	for _, step := range steps {
		if step == nil {
			continue
		}
		appendEntry(orchestration.ExecutionEntryOfStep(step))
	}
	return sdomain.AggregateExecution(entries)
}

// EvaluateExecutionUsage applies the declared limits to an aggregated ledger.
// A turn is a sealed step, so MaxTurns is reached before the next call would
// complete it (ADR 0046 D6). nextEstimate is the prompt about to be sent, or
// zero when it is not known yet. The refusal is the domain error every route
// turns into one escalated terminal state (ADR 0046 D5).
func EvaluateExecutionUsage(usage sdomain.ExecutionUsage, budget sdomain.ExecutionBudget, nextEstimate int) error {
	const costEpsilon = 1e-9
	exceeded := sdomain.ErrExecutionBudgetExceeded{Used: usage, Max: budget}
	switch {
	case budget.MaxTurns > 0 && usage.Turns >= budget.MaxTurns:
		exceeded.Limit = "turns"
		return &exceeded
	case budget.MaxTokens > 0 && (usage.Tokens >= budget.MaxTokens ||
		(nextEstimate > 0 && usage.Tokens+nextEstimate > budget.MaxTokens)):
		exceeded.Limit = "tokens"
		return &exceeded
	case budget.MaxCostUSD > 0 && usage.CostUSD >= budget.MaxCostUSD-costEpsilon:
		exceeded.Limit = "cost"
		return &exceeded
	}
	return nil
}
