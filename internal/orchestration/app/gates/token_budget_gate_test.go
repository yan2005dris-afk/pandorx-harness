package gates

import (
	"errors"
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

func TestEvaluateTokenBudget(t *testing.T) {
	measuredTrue := true
	measuredFalse := false

	steps := []*orchestration.StepRecord{
		{
			StepID:            "s1",
			TokensIn:          600,
			TokensOut:         200,
			CostUSD:           0.10,
			TokensInMeasured:  &measuredTrue,
			TokensOutMeasured: &measuredTrue,
			CostMeasured:      &measuredTrue,
		},
		{
			StepID:            "s2",
			TokensIn:          300,
			TokensOut:         100,
			CostUSD:           0.05,
			TokensInMeasured:  &measuredTrue,
			TokensOutMeasured: &measuredTrue,
			CostMeasured:      &measuredTrue,
		},
		{
			// Unmeasured noise must be ignored when explicitly flagged false.
			StepID:            "s3",
			TokensIn:          99999,
			TokensOut:         99999,
			CostUSD:           99.0,
			TokensInMeasured:  &measuredFalse,
			TokensOutMeasured: &measuredFalse,
			CostMeasured:      &measuredFalse,
		},
	}

	tests := []struct {
		name       string
		steps      []*orchestration.StepRecord
		maxTokens  int
		maxCostUSD float64
		wantExceed bool
	}{
		{
			name:       "zero budgets disable gate",
			steps:      steps,
			maxTokens:  0,
			maxCostUSD: 0,
			wantExceed: false,
		},
		{
			name:       "exact token and cost boundary passes",
			steps:      steps,
			maxTokens:  1200,
			maxCostUSD: 0.15,
			wantExceed: false,
		},
		{
			name:       "exceeding maxTokens fails closed",
			steps:      steps,
			maxTokens:  1199,
			maxCostUSD: 1.00,
			wantExceed: true,
		},
		{
			name:       "exceeding maxCostUSD fails closed",
			steps:      steps,
			maxTokens:  5000,
			maxCostUSD: 0.14,
			wantExceed: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := EvaluateTokenBudget(tt.steps, tt.maxTokens, tt.maxCostUSD)
			if !tt.wantExceed {
				if err != nil {
					t.Fatalf("EvaluateTokenBudget unexpected error: %v", err)
				}
				return
			}
			var budgetErr *TokenBudgetExceededError
			if !errors.As(err, &budgetErr) {
				t.Fatalf("expected *TokenBudgetExceededError, got %T (%v)", err, err)
			}
		})
	}
}
