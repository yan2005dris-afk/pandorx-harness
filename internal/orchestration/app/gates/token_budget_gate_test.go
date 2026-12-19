package gates

import (
	"errors"
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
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
			EstimatedTokens:   800,
		},
		{
			StepID:            "s2",
			TokensIn:          300,
			TokensOut:         100,
			CostUSD:           0.05,
			TokensInMeasured:  &measuredTrue,
			TokensOutMeasured: &measuredTrue,
			CostMeasured:      &measuredTrue,
			EstimatedTokens:   400,
		},
		{
			// Unmeasured noise must be ignored when explicitly flagged false,
			// and a legacy step without an own estimate stays unknown.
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
			name:       "just under the token and cost boundary passes",
			steps:      steps,
			maxTokens:  1201,
			maxCostUSD: 0.16,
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
			err := EvaluateExecutionBudget(tt.steps, nil, sdomain.ExecutionBudget{MaxTokens: tt.maxTokens, MaxCostUSD: tt.maxCostUSD}, 0)
			if !tt.wantExceed {
				if err != nil {
					t.Fatalf("EvaluateTokenBudget unexpected error: %v", err)
				}
				return
			}
			var budgetErr *sdomain.ErrExecutionBudgetExceeded
			if !errors.As(err, &budgetErr) || budgetErr.Used.Unverified == 0 {
				t.Fatalf("expected an unverified *ErrExecutionBudgetExceeded, got %T (%v)", err, err)
			}
		})
	}
}
