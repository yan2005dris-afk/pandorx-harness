package gates

import (
	"fmt"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// TokenBudgetExceededError is returned when a lineage's cumulative measured
// token usage or cost exceeds the budget declared in FlowSpec.
type TokenBudgetExceededError struct {
	UsedTokens  int
	MaxTokens   int
	UsedCostUSD float64
	MaxCostUSD  float64
}

func (e *TokenBudgetExceededError) Error() string {
	return fmt.Sprintf("token budget gate: usage (tokens=%d max=%d, cost=$%.6f max=$%.6f) exceeded budget",
		e.UsedTokens, e.MaxTokens, e.UsedCostUSD, e.MaxCostUSD)
}

// EvaluateTokenBudget sums measured tokens and costs across sealed steps and
// fails closed if either positive budget threshold is exceeded. Zero or negative
// limits disable the corresponding check.
func EvaluateTokenBudget(steps []*orchestration.StepRecord, maxTokens int, maxCostUSD float64) error {
	if maxTokens <= 0 && maxCostUSD <= 0 {
		return nil
	}

	var usedTokens int
	var usedCost float64

	for _, s := range steps {
		if s == nil {
			continue
		}
		if isMeasuredInt(s.TokensInMeasured, s.TokensIn) {
			usedTokens += s.TokensIn
		}
		if isMeasuredInt(s.TokensOutMeasured, s.TokensOut) {
			usedTokens += s.TokensOut
		}
		if isMeasuredCost(s.CostMeasured, s.CostUSD) {
			usedCost += s.CostUSD
		}
	}

	const costEpsilon = 1e-9
	if (maxTokens > 0 && usedTokens > maxTokens) || (maxCostUSD > 0 && usedCost > maxCostUSD+costEpsilon) {
		return &TokenBudgetExceededError{
			UsedTokens:  usedTokens,
			MaxTokens:   maxTokens,
			UsedCostUSD: usedCost,
			MaxCostUSD:  maxCostUSD,
		}
	}
	return nil
}

func isMeasuredInt(flag *bool, value int) bool {
	if flag != nil {
		return *flag
	}
	return value > 0
}

func isMeasuredCost(flag *bool, value float64) bool {
	if flag != nil {
		return *flag
	}
	return value > 0
}
