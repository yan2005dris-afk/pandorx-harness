package sqlite_test

import (
	"context"
	"errors"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestDelegateJobRetrySchedulingIsDurableAndClaimWaitsUntilDue(t *testing.T) {
	path := newTestDBPath(t)
	db1, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	repo1 := projectsqlite.NewDelegateJobRepositorySQLite(db1.DB)
	ctx := context.Background()
	if err := repo1.Enqueue(ctx, &project.DelegateJob{
		ID: "job-retry", Role: "implementer", Provider: "mock", Model: "m", Task: "x", MaxAttempts: 4,
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	first, err := repo1.Claim(ctx, "worker-1", time.Minute)
	if err != nil {
		t.Fatalf("initial claim: %v", err)
	}
	failedAt := time.Now().UTC()
	decision := project.EvaluateDelegateRecovery(project.DelegateRecoveryCauseTransientBeforeEffect, 0)
	nextAttemptAt := failedAt.Add(decision.Delay)
	if err := repo1.ScheduleRetry(ctx, leaseOf(first), decision, "transient_before_effect", failedAt, nextAttemptAt); err != nil {
		t.Fatalf("schedule retry: %v", err)
	}
	if err := db1.Close(); err != nil {
		t.Fatal(err)
	}

	db2, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	repo2 := projectsqlite.NewDelegateJobRepositorySQLite(db2.DB)
	queued, err := repo2.Get(ctx, first.ID)
	if err != nil {
		t.Fatalf("get scheduled retry after reopen: %v", err)
	}
	if queued.State != string(project.DelegateJobQueued) || queued.RetryCount != 1 || queued.MaxAttempts != 4 ||
		queued.LastErrorCode != "transient_before_effect" || !queued.NextAttemptAt.Equal(nextAttemptAt) {
		t.Fatalf("scheduled retry = %+v", queued)
	}
	if _, err := repo2.Claim(ctx, "worker-2", time.Minute); !errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
		t.Fatalf("claim before next_attempt_at = %v, want ErrNoQueuedJob", err)
	}
	if _, err := db2.ExecContext(ctx, `UPDATE delegation_jobs SET next_attempt_at = ?, queued_at = ? WHERE id = ?`, time.Now().UTC().Add(-time.Second), time.Now().UTC().Add(-time.Second), first.ID); err != nil {
		t.Fatalf("make retry due: %v", err)
	}
	second, err := repo2.Claim(ctx, "worker-2", time.Minute)
	if err != nil {
		t.Fatalf("claim due retry: %v", err)
	}
	if second.RetryCount != 1 || second.LeaseGeneration != first.LeaseGeneration+1 || second.AttemptID == first.AttemptID {
		t.Fatalf("retry claim lost distinct durable counters: first=%+v second=%+v", first, second)
	}
}

func TestDelegateJobRetrySchedulingRejectsExpiredLease(t *testing.T) {
	db, err := platsqlite.Open(newTestDBPath(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	if err := repo.Enqueue(ctx, &project.DelegateJob{
		ID: "job-retry-expired-lease", Role: "implementer", Provider: "mock", Model: "m", Task: "x", MaxAttempts: 4,
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}

	now := time.Now().UTC()
	failedAt := now.Add(-2 * time.Minute)
	leaseExpiredAt := now.Add(-time.Minute)
	if _, err := db.ExecContext(ctx, `UPDATE delegation_jobs SET lease_expires_at = ? WHERE id = ?`, leaseExpiredAt, claimed.ID); err != nil {
		t.Fatalf("expire lease: %v", err)
	}
	decision := project.EvaluateDelegateRecovery(project.DelegateRecoveryCauseTransientBeforeEffect, 0)
	err = repo.ScheduleRetry(ctx, leaseOf(claimed), decision, "transient_before_effect", failedAt, failedAt.Add(decision.Delay))
	if !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("schedule retry with expired lease = %v, want ErrLeaseLost", err)
	}
}

func TestDelegateJobRetrySchedulingRejectsDisabledPolicy(t *testing.T) {
	repo, _ := newTestDelegateRepo(t)
	ctx := context.Background()
	if err := repo.Enqueue(ctx, &project.DelegateJob{
		ID: "job-retry-disabled", Role: "implementer", Provider: "mock", Model: "m", Task: "x", MaxAttempts: 1,
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	decision := project.EvaluateDelegateRecoveryWithPolicy(project.DelegateRecoveryCauseTransientBeforeEffect, 0, 1, nil)
	scheduler, ok := repo.(delegate_jobs.RetrySchedulerRepository)
	if !ok {
		t.Fatal("repository does not implement RetrySchedulerRepository")
	}
	if err := scheduler.ScheduleRetry(ctx, leaseOf(claimed), decision, "transient_before_effect", time.Now().UTC(), time.Now().UTC().Add(time.Second)); !errors.Is(err, delegate_jobs.ErrRetryNotAllowed) {
		t.Fatalf("schedule retry with disabled policy = %v, want ErrRetryNotAllowed", err)
	}
}
