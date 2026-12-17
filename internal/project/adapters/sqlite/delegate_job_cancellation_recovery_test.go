package sqlite_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func newCancellationRepo(t *testing.T) (*platsqlite.DB, *projectsqlite.DelegateJobRepositorySQLite) {
	t.Helper()
	db, err := platsqlite.Open(newTestDBPath(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
}

func claimAndRequestCancellation(t *testing.T, repo *projectsqlite.DelegateJobRepositorySQLite, id string) *project.DelegateJob {
	t.Helper()
	ctx := context.Background()
	enqueueJob(t, repo, id)
	claimed, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatalf("claim %s: %v", id, err)
	}
	if _, err := repo.RequestCancellation(ctx, claimed.ID, ""); err != nil {
		t.Fatalf("request cancellation %s: %v", id, err)
	}
	return claimed
}

func assertCancellationCause(t *testing.T, repo *projectsqlite.DelegateJobRepositorySQLite, jobID, cause string, want int) {
	t.Helper()
	events, err := repo.ListJobEvents(context.Background(), jobID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	got := 0
	for _, event := range events {
		if event.CauseCode == cause {
			got++
		}
	}
	if got != want {
		t.Fatalf("%s events = %d, want %d: %+v", cause, got, want, events)
	}
}

func TestCancellationReconciliationRepairsOnlyAttemptEvidence(t *testing.T) {
	db, repo := newCancellationRepo(t)
	ctx := context.Background()
	cancelling := claimAndRequestCancellation(t, repo, "cancel-evidence")

	// The attempt is still live: the conservative default must not close the job.
	if got, err := repo.ReconcileCancellation(ctx, cancelling.ID, false); err != nil || got.Changed || got.State != project.DelegateJobCancelling {
		t.Fatalf("reconcile live attempt = %+v, %v", got, err)
	}
	// A failed attempt does not prove that the managed process stopped.
	if _, err := db.ExecContext(ctx, `UPDATE delegation_attempts SET state = 'failed' WHERE id = ?`, cancelling.AttemptID); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.ReconcileCancellation(ctx, cancelling.ID, false); err != nil || got.Changed {
		t.Fatalf("reconcile failed attempt = %+v, %v", got, err)
	}
	forced, err := repo.ReconcileCancellation(ctx, cancelling.ID, true)
	if err != nil || !forced.Changed || !forced.Forced || forced.State != project.DelegateJobFailed || forced.ResultCode != "cancellation_indeterminate" {
		t.Fatalf("forced reconciliation = %+v, %v", forced, err)
	}
	stored, err := repo.Get(ctx, cancelling.ID)
	if err != nil || stored.ClaimedBy != "" || !stored.LeaseExpiresAt.IsZero() || stored.Error == "" || stored.FinishedAt.IsZero() {
		t.Fatalf("forced job = %+v, %v", stored, err)
	}
	if got, err := repo.ReconcileCancellation(ctx, cancelling.ID, true); err != nil || got.Changed {
		t.Fatalf("repeated force = %+v, %v", got, err)
	}
	assertCancellationCause(t, repo, cancelling.ID, project.JobEventCauseCancellationIndeterminate, 1)
}

func TestCancellationReconciliationFromCancelledAttemptAndClaim(t *testing.T) {
	db, repo := newCancellationRepo(t)
	ctx := context.Background()
	cancelling := claimAndRequestCancellation(t, repo, "cancel-terminal-attempt")

	// A live attempt keeps the job pending across claim attempts.
	if _, err := repo.Claim(ctx, "worker-2", time.Minute); !errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
		t.Fatalf("claim with live attempt = %v, want ErrNoQueuedJob", err)
	}
	if stored, _ := repo.Get(ctx, cancelling.ID); stored.State != string(project.DelegateJobCancelling) {
		t.Fatalf("live attempt was reconciled: %+v", stored)
	}
	// A cancelled attempt is evidence: the next claim repairs the job even
	// when there is no other work to claim.
	if _, err := db.ExecContext(ctx, `UPDATE delegation_attempts SET state = 'cancelled', finished_at = ? WHERE id = ?`, time.Now().UTC(), cancelling.AttemptID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Claim(ctx, "worker-2", time.Minute); !errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
		t.Fatalf("claim during repair = %v, want ErrNoQueuedJob", err)
	}
	stored, err := repo.Get(ctx, cancelling.ID)
	if err != nil || stored.State != string(project.DelegateJobCancelled) || stored.ResultCode != "cancelled" ||
		stored.ClaimedBy != "" || !stored.LeaseExpiresAt.IsZero() {
		t.Fatalf("repaired job = %+v, %v", stored, err)
	}
	if got, err := repo.ReconcileCancellation(ctx, cancelling.ID, false); err != nil || got.Changed {
		t.Fatalf("repeated reconciliation = %+v, %v", got, err)
	}
	assertCancellationCause(t, repo, cancelling.ID, project.JobEventCauseCancellationReconciled, 1)
}

func TestCancellationRecordsResultAndClearsRetryAndLease(t *testing.T) {
	_, repo := newCancellationRepo(t)
	ctx := context.Background()
	enqueueJob(t, repo, "cancel-retry")
	claimed, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	failedAt := time.Now().UTC()
	decision := project.EvaluateDelegateRecovery(project.DelegateRecoveryCauseTransientBeforeEffect, 0)
	if err := repo.ScheduleRetry(ctx, leaseOf(claimed), decision, "transient_before_effect", failedAt, failedAt.Add(decision.Delay)); err != nil {
		t.Fatalf("schedule retry: %v", err)
	}
	if _, err := repo.RequestCancellation(ctx, claimed.ID, ""); err != nil {
		t.Fatalf("cancel retry: %v", err)
	}
	stored, err := repo.Get(ctx, claimed.ID)
	if err != nil || stored.State != string(project.DelegateJobCancelled) || stored.ResultCode != "cancelled" ||
		!stored.NextAttemptAt.IsZero() || stored.LastErrorCode != "" {
		t.Fatalf("cancelled retry = %+v, %v", stored, err)
	}

	enqueueJob(t, repo, "cancel-confirm")
	confirmed, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RequestCancellation(ctx, confirmed.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := repo.ConfirmCancellation(ctx, leaseOf(confirmed), "lineage", "step", "partial", time.Now().UTC()); err != nil {
		t.Fatalf("confirm cancellation: %v", err)
	}
	stored, err = repo.Get(ctx, confirmed.ID)
	if err != nil || stored.State != string(project.DelegateJobCancelled) || stored.ResultCode != "cancelled" ||
		stored.ClaimedBy != "" || !stored.LeaseExpiresAt.IsZero() {
		t.Fatalf("confirmed cancellation = %+v, %v", stored, err)
	}
}

func TestCancellationAndRetryRaceHasOneWinner(t *testing.T) {
	first, second := openTwoConnections(t)
	repoA := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	repoB := projectsqlite.NewDelegateJobRepositorySQLite(second.DB)
	ctx := context.Background()
	enqueueJob(t, repoA, "cancel-retry-race")
	claimed, err := repoA.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	failedAt := time.Now().UTC()
	decision := project.EvaluateDelegateRecovery(project.DelegateRecoveryCauseTransientBeforeEffect, 0)
	start := make(chan struct{})
	retryResults, cancelResults := make(chan error, 1), make(chan error, 1)
	go func() {
		<-start
		retryResults <- repoA.ScheduleRetry(ctx, leaseOf(claimed), decision, "transient_before_effect", failedAt, failedAt.Add(decision.Delay))
	}()
	go func() {
		<-start
		_, err := repoB.RequestCancellation(ctx, claimed.ID, "")
		cancelResults <- err
	}()
	close(start)
	retryErr, cancelErr := <-retryResults, <-cancelResults
	if cancelErr != nil {
		t.Fatalf("cancellation: %v", cancelErr)
	}
	stored, err := repoA.Get(ctx, claimed.ID)
	if err != nil {
		t.Fatal(err)
	}
	switch stored.State {
	case string(project.DelegateJobCancelling):
		// Cancellation won the row: the retry must have lost its lease.
		if !errors.Is(retryErr, delegate_jobs.ErrLeaseLost) {
			t.Fatalf("retry after cancellation = %v, want ErrLeaseLost", retryErr)
		}
	case string(project.DelegateJobCancelled):
		// The retry won the row first; cancellation then cancelled the queued retry.
		if retryErr != nil || stored.ResultCode != "cancelled" || !stored.NextAttemptAt.IsZero() {
			t.Fatalf("retry before cancellation = %v, job = %+v", retryErr, stored)
		}
	default:
		t.Fatalf("job was left in %q after cancellation: %+v", stored.State, stored)
	}
}

func TestCancellationReasonPersistsAcrossConfirmationAndConnections(t *testing.T) {
	first, second := openTwoConnections(t)
	repoA := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	repoB := projectsqlite.NewDelegateJobRepositorySQLite(second.DB)
	ctx := context.Background()

	enqueueJob(t, repoA, "cancel-reason-queued")
	firstReason := "human_requested: deploy freeze"
	if _, err := repoA.RequestCancellation(ctx, "cancel-reason-queued", firstReason); err != nil {
		t.Fatalf("cancel queued: %v", err)
	}
	if _, err := repoA.RequestCancellation(ctx, "cancel-reason-queued", "human_requested: later"); err != nil {
		t.Fatalf("repeat cancellation: %v", err)
	}
	stored, err := repoB.Get(ctx, "cancel-reason-queued")
	if err != nil || stored.CancelReason != firstReason {
		t.Fatalf("queued reason = %+v, %v; want %q", stored, err, firstReason)
	}

	enqueueJob(t, repoA, "cancel-reason-running")
	claimed, err := repoA.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	reason := "human_requested: incident 42"
	if _, err := repoA.RequestCancellation(ctx, claimed.ID, reason); err != nil {
		t.Fatalf("cancel running: %v", err)
	}
	if stored, err := repoB.Get(ctx, claimed.ID); err != nil || stored.CancelReason != reason {
		t.Fatalf("cancelling reason = %+v, %v", stored, err)
	}
	if err := repoA.ConfirmCancellation(ctx, leaseOf(claimed), "lineage", "step", "partial", time.Now().UTC()); err != nil {
		t.Fatalf("confirm cancellation: %v", err)
	}
	stored, err = repoB.Get(ctx, claimed.ID)
	if err != nil || stored.State != string(project.DelegateJobCancelled) || stored.CancelReason != reason {
		t.Fatalf("confirmed reason = %+v, %v", stored, err)
	}

	events, err := repoB.ListJobEvents(ctx, claimed.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	causes := map[string]bool{}
	for _, event := range events {
		if strings.Contains(event.CauseCode, "incident") {
			t.Fatalf("durable event leaked the motive: %+v", event)
		}
		causes[event.CauseCode] = true
	}
	if !causes[project.JobEventCauseCancellationRequested] || !causes[project.JobEventCauseCancellationConfirmed] {
		t.Fatalf("cancellation causes missing: %+v", events)
	}
}
