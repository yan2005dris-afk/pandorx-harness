package delegate_jobs

import (
	"testing"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// TestJobUsageMatchesTheExecutionLedger pins ADR 0046 D2: the Job total that
// `job stats` reports and the ledger that gates the next attempt are the same
// projection, so they can never disagree about what was spent.
func TestJobUsageMatchesTheExecutionLedger(t *testing.T) {
	measured := true
	steps := []StepUsage{
		{StepID: "s1", CostUSD: 0.5, CostMeasured: &measured, EstimatedTokens: 120},
		{StepID: "s2", EstimatedTokens: 80},
		{StepID: "legacy"},
	}
	stats := ProjectJobStats(StatsInput{Job: project.DelegateJob{ID: "j", MaxTokens: 500, MaxTurns: 10}, Steps: steps, AsOf: time.Now()})
	entries := make([]sdomain.ExecutionEntry, 0, len(steps))
	for _, step := range steps {
		entries = append(entries, step.ExecutionEntry())
	}
	if got, want := stats.Usage.ExecutionUsage(), sdomain.AggregateExecution(entries); got != want {
		t.Fatalf("job usage = %+v, ledger = %+v", got, want)
	}
	if got := stats.ExecutionBudget; got.Budget.MaxTokens != 500 || got.Used.Tokens != 200 ||
		got.Remaining.MaxTokens != 300 || got.Remaining.MaxTurns != 7 || got.Used.Unverified != 1 {
		t.Fatalf("execution budget = %+v, want the declared budget minus the known spend", got)
	}
}
