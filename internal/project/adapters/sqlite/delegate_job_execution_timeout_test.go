package sqlite_test

import (
	"context"
	"errors"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func failExecutionTimeout(repo *projectsqlite.DelegateJobRepositorySQLite, lease delegate_jobs.Lease) error {
	return repo.FailExecutionTimeout(context.Background(), lease, "", "", "",
		delegate_jobs.ExecutionTimeoutIndeterminateResultCode, "deadline exceeded", `{"usage":"unknown"}`, time.Now().UTC())
}

// TestFailExecutionTimeoutYieldsToPendingCancellation is S6: a pending human
// cancellation wins. The timeout writes nothing, publishes no timeout event and
// leaves the attempt open for the cancellation to confirm.
func TestFailExecutionTimeoutYieldsToPendingCancellation(t *testing.T) {
	_, repo := newCancellationRepo(t)
	ctx := context.Background()
	enqueueJob(t, repo, "timeout-vs-cancel")
	claimed, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RequestCancellation(ctx, claimed.ID, "human asked"); err != nil {
		t.Fatal(err)
	}
	if err := failExecutionTimeout(repo, leaseOf(claimed)); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("FailExecutionTimeout on a cancelling job = %v, want ErrLeaseLost", err)
	}
	stored, err := repo.Get(ctx, claimed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.State != string(project.DelegateJobCancelling) {
		t.Fatalf("cancelling job was rewritten by the timeout: %+v", stored)
	}
	assertCancellationCause(t, repo, claimed.ID, project.JobEventCauseExecutionTimeout, 0)
	assertCancellationCause(t, repo, claimed.ID, project.JobEventCauseCancellationRequested, 1)
	attempts, err := repo.ListAttempts(ctx, claimed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 1 || attempts[0].State == project.DelegateAttemptFailed {
		t.Fatalf("attempt was closed by the timeout: %+v", attempts)
	}
	if err := repo.ConfirmCancellation(ctx, leaseOf(claimed), "", "", "", time.Now().UTC()); err != nil {
		t.Fatalf("confirm cancellation after the timeout lost: %v", err)
	}
	if stored, err = repo.Get(ctx, claimed.ID); err != nil || stored.State != string(project.DelegateJobCancelled) {
		t.Fatalf("confirmed cancellation = %+v, %v", stored, err)
	}
}

// TestFailExecutionTimeoutYieldsToExpiredLease is S6: an expired lease keeps
// its lease_expired_indeterminate outcome and the timeout publishes nothing.
func TestFailExecutionTimeoutYieldsToExpiredLease(t *testing.T) {
	first, second := openTwoConnections(t)
	repoA := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	repoB := projectsqlite.NewDelegateJobRepositorySQLite(second.DB)
	ctx := context.Background()
	enqueueJob(t, repoA, "timeout-vs-lease")
	claimed, err := repoA.Claim(ctx, "worker-a", 20*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	// The second worker finalizes the expired lease before it looks for work.
	if _, err := repoB.Claim(ctx, "worker-b", time.Minute); !errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
		t.Fatalf("second claim = %v, want ErrNoQueuedJob after finalizing the expired lease", err)
	}
	if err := failExecutionTimeout(repoA, leaseOf(claimed)); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("FailExecutionTimeout on an expired lease = %v, want ErrLeaseLost", err)
	}
	stored, err := repoA.Get(ctx, claimed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.State != string(project.DelegateJobFailed) || stored.ResultCode != "lease_expired_indeterminate" {
		t.Fatalf("expired lease outcome was rewritten: %+v", stored)
	}
	assertCancellationCause(t, repoA, claimed.ID, project.JobEventCauseExecutionTimeout, 0)
	assertCancellationCause(t, repoA, claimed.ID, project.JobEventCauseLeaseExpiredIndeterminate, 1)
	attempts, err := repoA.ListAttempts(ctx, claimed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 1 || attempts[0].State != project.DelegateAttemptLeaseLost {
		t.Fatalf("expired lease attempts = %+v, want one lease_lost attempt", attempts)
	}
}

// TestExecutionTimeoutAndCancellationRaceHasOneWinner is S6/S8: two
// connections race the timeout and the human cancellation. Whichever order the
// database serializes them in, the loser must not rewrite the winner.
func TestExecutionTimeoutAndCancellationRaceHasOneWinner(t *testing.T) {
	first, second := openTwoConnections(t)
	repoA := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	repoB := projectsqlite.NewDelegateJobRepositorySQLite(second.DB)
	ctx := context.Background()
	enqueueJob(t, repoA, "timeout-cancel-race")
	claimed, err := repoA.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	timeoutResult, cancelResult := make(chan error, 1), make(chan error, 1)
	go func() {
		<-start
		timeoutResult <- failExecutionTimeout(repoA, leaseOf(claimed))
	}()
	go func() {
		<-start
		_, err := repoB.RequestCancellation(ctx, claimed.ID, "human")
		cancelResult <- err
	}()
	close(start)
	timeoutErr, cancelErr := <-timeoutResult, <-cancelResult
	stored, err := repoA.Get(ctx, claimed.ID)
	if err != nil {
		t.Fatal(err)
	}
	switch stored.State {
	case string(project.DelegateJobCancelling):
		if !errors.Is(timeoutErr, delegate_jobs.ErrLeaseLost) || cancelErr != nil {
			t.Fatalf("cancellation won but timeout/cancel = %v/%v", timeoutErr, cancelErr)
		}
		assertCancellationCause(t, repoA, claimed.ID, project.JobEventCauseExecutionTimeout, 0)
	case string(project.DelegateJobFailed):
		if timeoutErr != nil || stored.ResultCode != delegate_jobs.ExecutionTimeoutIndeterminateResultCode {
			t.Fatalf("timeout won but timeout/cancel = %v/%v, job %+v", timeoutErr, cancelErr, stored)
		}
		if !errors.Is(cancelErr, delegate_jobs.ErrNotCancelable) {
			t.Fatalf("cancellation after the timeout = %v, want ErrNotCancelable", cancelErr)
		}
	default:
		t.Fatalf("job left in %q: %+v", stored.State, stored)
	}
}
