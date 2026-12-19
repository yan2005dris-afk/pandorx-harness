package gates

import (
	"fmt"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// TokenBudgetExceededError is the typed refusal of the execution budget gate.
// The name is historical: it now covers tokens, cost and turns. Limit names the
// exhausted dimension ("tokens", "cost" or "turns").
type TokenBudgetExceededError struct {
	Limit       string
	UsedTokens  int
	MaxTokens   int
	UsedCostUSD float64
	MaxCostUSD  float64
	UsedTurns   int
	MaxTurns    int
	// Unverified reports that some sealed steps had no own estimate: the
	// totals are then a lower bound, never a measurement.
	Unverified bool
}

func (e *TokenBudgetExceededError) Error() string {
	msg := fmt.Sprintf("execution budget gate: %s exhausted (tokens=%d max=%d, cost=$%.6f max=$%.6f, turns=%d max=%d)",
		e.Limit, e.UsedTokens, e.MaxTokens, e.UsedCostUSD, e.MaxCostUSD, e.UsedTurns, e.MaxTurns)
	if e.Unverified {
		msg += " [unverified: some sealed steps carry no own estimate]"
	}
	return msg
}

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
		appendEntry(sdomain.ExecutionEntry{
			StepID:          step.StepID,
			EstimatedTokens: step.EstimatedTokens,
			CostUSD:         step.CostUSD,
			CostMeasured:    isMeasuredCost(step.CostMeasured, step.CostUSD),
		})
	}
	return sdomain.AggregateExecution(entries)
}

// EvaluateExecutionUsage applies the declared limits to an aggregated ledger.
// A turn is a sealed step, so MaxTurns is reached before the next call would
// complete it (ADR 0046 D6). nextEstimate is the prompt about to be sent, or
// zero when it is not known yet.
func EvaluateExecutionUsage(usage sdomain.ExecutionUsage, budget sdomain.ExecutionBudget, nextEstimate int) error {
	const costEpsilon = 1e-9
	exceeded := TokenBudgetExceededError{
		UsedTokens: usage.Tokens, MaxTokens: budget.MaxTokens,
		UsedCostUSD: usage.CostUSD, MaxCostUSD: budget.MaxCostUSD,
		UsedTurns: usage.Turns, MaxTurns: budget.MaxTurns,
		Unverified: usage.Unverified > 0,
	}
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

func isMeasuredCost(flag *bool, value float64) bool {
	if flag != nil {
		return *flag
	}
	return value > 0
}
