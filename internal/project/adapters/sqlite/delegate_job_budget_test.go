package sqlite_test

import (
	"context"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func budgetJob(id string) *project.DelegateJob {
	return &project.DelegateJob{
		ID: id, Role: "implementer", Provider: "mock", Model: "m", Task: "budgeted work",
		TicketID: "ticket-1", MaxAttempts: 4,
		MaxTokens: 12_000, MaxCostUSD: 2.5, MaxTurns: 7,
	}
}

func TestDelegateJobExecutionBudgetIsPersistedAndRead(t *testing.T) {
	path := newTestDBPath(t)
	ctx := context.Background()
	db1, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := projectsqlite.NewDelegateJobRepositorySQLite(db1.DB).Enqueue(ctx, budgetJob("job-budget")); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	_ = db1.Close()

	db2, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	got, err := projectsqlite.NewDelegateJobRepositorySQLite(db2.DB).Get(ctx, "job-budget")
	if err != nil {
		t.Fatalf("get after reopen: %v", err)
	}
	want := project.DelegateJob{MaxTokens: 12_000, MaxCostUSD: 2.5, MaxTurns: 7}.ExecutionBudget()
	if got.ExecutionBudget() != want {
		t.Fatalf("budget = %+v, want %+v", got.ExecutionBudget(), want)
	}
	// A legacy row without the columns reads the zero budget, never a cap.
	if !(project.DelegateJob{}).ExecutionBudget().IsZero() {
		t.Fatal("a legacy job without budget columns must read the zero budget")
	}
}

// TestDelegateJobRetryKeepsTheExecutionBudget is ADR 0046 D1 for the Job:
// scheduling a retry re-queues the same row, so the budget neither resets nor
// duplicates across attempts.
func TestDelegateJobRetryKeepsTheExecutionBudget(t *testing.T) {
	db, err := platsqlite.Open(newTestDBPath(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	budget := budgetJob("job-budget-retry").ExecutionBudget()
	if err := repo.Enqueue(ctx, budgetJob("job-budget-retry")); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	first, err := repo.Claim(ctx, "worker-1", time.Minute)
	if err != nil {
		t.Fatalf("initial claim: %v", err)
	}
	failedAt := time.Now().UTC()
	decision := project.EvaluateDelegateRecovery(project.DelegateRecoveryCauseTransientBeforeEffect, 0)
	if err := repo.ScheduleRetry(ctx, leaseOf(first), decision, "transient_before_effect", failedAt, failedAt.Add(decision.Delay)); err != nil {
		t.Fatalf("schedule retry: %v", err)
	}
	queued, err := repo.Get(ctx, first.ID)
	if err != nil {
		t.Fatalf("get scheduled retry: %v", err)
	}
	if queued.RetryCount != 1 || queued.ExecutionBudget() != budget {
		t.Fatalf("retry budget = %+v (retries %d), want the same %+v", queued.ExecutionBudget(), queued.RetryCount, budget)
	}
	if _, err := db.ExecContext(ctx, `UPDATE delegation_jobs SET next_attempt_at = ?, queued_at = ? WHERE id = ?`, failedAt.Add(-time.Second), failedAt.Add(-time.Second), first.ID); err != nil {
		t.Fatalf("make retry due: %v", err)
	}
	second, err := repo.Claim(ctx, "worker-2", time.Minute)
	if err != nil {
		t.Fatalf("claim due retry: %v", err)
	}
	if second.ExecutionBudget() != budget {
		t.Fatalf("second attempt budget = %+v, want %+v", second.ExecutionBudget(), budget)
	}
}

// TestDelegateJobRequestsDifferingOnlyInBudgetAreNotDeduplicated keeps the
// fingerprint and the implicit queued-job reconciliation honest: a smaller
// budget is a different request, even for the same ticket and task text.
func TestDelegateJobRequestsDifferingOnlyInBudgetAreNotDeduplicated(t *testing.T) {
	repo, _ := newTestDelegateRepo(t)
	ctx := context.Background()
	first := budgetJob("job-budget-a")
	if err := repo.Enqueue(ctx, first); err != nil {
		t.Fatalf("enqueue first: %v", err)
	}
	second := budgetJob("job-budget-b")
	second.MaxTurns = 3
	if err := repo.Enqueue(ctx, second); err != nil {
		t.Fatalf("enqueue second: %v", err)
	}
	if first.ID == second.ID || first.RequestHash == second.RequestHash {
		t.Fatalf("a tighter budget was merged into the first job: %q vs %q", first.ID, second.ID)
	}
	stored, err := repo.Get(ctx, second.ID)
	if err != nil {
		t.Fatalf("get second: %v", err)
	}
	if stored.MaxTurns != 3 {
		t.Fatalf("second job turns = %d, want its own 3", stored.MaxTurns)
	}
	// The same request is still reconciled instead of duplicated.
	again := budgetJob("job-budget-c")
	if err := repo.Enqueue(ctx, again); err != nil {
		t.Fatalf("enqueue again: %v", err)
	}
	if again.ID != first.ID {
		t.Fatalf("an equal request created %q instead of reusing %q", again.ID, first.ID)
	}
}
