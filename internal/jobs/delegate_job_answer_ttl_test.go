package jobs_test

import (
	"errors"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

// answerPausedJob drives the real answer path on a paused Job and returns the
// durable row after the answer.
func answerPausedJob(t *testing.T, repo *jobs.DelegateJobRepositorySQLite, id string) *jobs.DelegateJob {
	t.Helper()
	createHumanInputCheckpoint(t, repo, id)
	if err := jobs.AnswerCheckpoint(t.Context(), repo, jobs.AnswerInput{
		JobID: id, Selections: []string{"SQLite"}, Surface: jobs.AnswerSurfaceCLI,
	}, "tester"); err != nil {
		t.Fatalf("answer checkpoint: %v", err)
	}
	job, err := repo.Get(t.Context(), id)
	if err != nil {
		t.Fatalf("get answered job: %v", err)
	}
	return job
}

// ageQueuedJob moves the queue entry into the past so the TTL is clearly
// exceeded without sleeping.
func ageQueuedJob(t *testing.T, db *sqlite.DB, id string, age time.Duration) {
	t.Helper()
	if _, err := db.DB.ExecContext(t.Context(), `UPDATE delegation_jobs SET queued_at = ? WHERE id = ?`,
		time.Now().UTC().Add(-age), id); err != nil {
		t.Fatalf("age queued job %s: %v", id, err)
	}
}

// TestAnsweredJobIsNotExpiredByQueueTTL is A32.3/R3: an applied human answer is
// durable work. However long the queue wait grows, the next claim consumes it
// instead of expiring it.
func TestAnsweredJobIsNotExpiredByQueueTTL(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := jobs.NewDelegateJobRepositorySQLite(first.DB)
	svc := jobs.NewService(repo).WithQueueTTL(30 * time.Minute)

	answered := answerPausedJob(t, repo, "job-answered-ttl")
	if !answered.HumanAnswerPending {
		t.Fatalf("answered job = %+v, want the pending human answer marker", answered)
	}
	ageQueuedJob(t, first, answered.ID, time.Hour)

	resumed, err := svc.Claim(t.Context(), "worker", time.Minute)
	if err != nil {
		t.Fatalf("claim answered job: %v", err)
	}
	if resumed == nil || resumed.ID != answered.ID {
		t.Fatalf("claim = %+v, want the answered job %q", resumed, answered.ID)
	}
	if !resumed.ResumedFromAnswer {
		t.Fatal("claim did not report the pre-claim human answer snapshot")
	}
	if resumed.UserAnswer != `["SQLite"]` {
		t.Fatalf("claimed answer = %q, want the applied answer", resumed.UserAnswer)
	}
	stored, err := svc.Get(t.Context(), answered.ID)
	if err != nil {
		t.Fatalf("get claimed job: %v", err)
	}
	if stored.State != string(jobs.DelegateJobRunning) || stored.HumanAnswerPending {
		t.Fatalf("claimed row = state %q marker %t, want running and consumed", stored.State, stored.HumanAnswerPending)
	}
}

// TestUnansweredJobStillExpiresByQueueTTL is the other half of A32.3: the
// exemption belongs to human answers only; a Job nobody answered keeps the
// historical expiration.
func TestUnansweredJobStillExpiresByQueueTTL(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := jobs.NewDelegateJobRepositorySQLite(first.DB)
	svc := jobs.NewService(repo).WithQueueTTL(30 * time.Minute)
	enqueueJob(t, repo, "job-unanswered-ttl")
	ageQueuedJob(t, first, "job-unanswered-ttl", time.Hour)

	got, err := svc.Claim(t.Context(), "worker", time.Minute)
	if got != nil || !errors.Is(err, jobs.ErrNoQueuedJob) {
		t.Fatalf("claim stale unanswered job = %+v, %v; want ErrNoQueuedJob", got, err)
	}
	stored, err := svc.Get(t.Context(), "job-unanswered-ttl")
	if err != nil {
		t.Fatalf("get expired job: %v", err)
	}
	if stored.State != string(jobs.DelegateJobExpired) || stored.Error != "job expired in queue" {
		t.Fatalf("stale job = state %q reason %q, want expired in queue", stored.State, stored.Error)
	}
}

// TestConsumedAnswerDoesNotExemptRetryFromQueueTTL proves the marker is consumed
// by the claim: a retry scheduled after executing the answered Job is a new
// bounded queue entry and does expire.
func TestConsumedAnswerDoesNotExemptRetryFromQueueTTL(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := jobs.NewDelegateJobRepositorySQLite(first.DB)
	svc := jobs.NewService(repo).WithQueueTTL(30 * time.Minute)
	ctx := t.Context()

	answered := answerPausedJob(t, repo, "job-answer-retry")
	claimed, err := svc.Claim(ctx, "worker", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("claim answered job: %+v, %v", claimed, err)
	}
	failedAt := time.Now().UTC()
	decision := jobs.EvaluateDelegateRecovery(jobs.DelegateRecoveryCauseTransientBeforeEffect, 0)
	if err := svc.ScheduleRetry(ctx, leaseOf(claimed), decision, "transient_before_effect", failedAt, failedAt.Add(decision.Delay)); err != nil {
		t.Fatalf("schedule retry: %v", err)
	}
	if _, err := first.DB.ExecContext(ctx, `UPDATE delegation_jobs SET next_attempt_at = ?, queued_at = ? WHERE id = ?`,
		time.Now().UTC().Add(-time.Second), time.Now().UTC().Add(-time.Hour), answered.ID); err != nil {
		t.Fatalf("make retry stale: %v", err)
	}

	got, err := svc.Claim(ctx, "worker", time.Minute)
	if got != nil || !errors.Is(err, jobs.ErrNoQueuedJob) {
		t.Fatalf("claim stale retry = %+v, %v; want ErrNoQueuedJob", got, err)
	}
	stored, err := svc.Get(ctx, answered.ID)
	if err != nil {
		t.Fatalf("get retried job: %v", err)
	}
	if stored.State != string(jobs.DelegateJobExpired) {
		t.Fatalf("retry after a consumed answer = state %q, want expired", stored.State)
	}
}

// TestPendingAnswerMarkerSurvivesReopen proves the marker is durable: closing
// and reopening the workspace keeps the exemption.
func TestPendingAnswerMarkerSurvivesReopen(t *testing.T) {
	path := newTestDBPath(t)
	first, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	repo := jobs.NewDelegateJobRepositorySQLite(first.DB)
	answerPausedJob(t, repo, "job-answer-reopen")
	if err := first.Close(); err != nil {
		t.Fatalf("close workspace: %v", err)
	}

	second, err := sqlite.Open(path)
	if err != nil {
		t.Fatalf("reopen workspace: %v", err)
	}
	defer func() { _ = second.Close() }()
	svc := jobs.NewService(jobs.NewDelegateJobRepositorySQLite(second.DB)).WithQueueTTL(30 * time.Minute)
	ageQueuedJob(t, second, "job-answer-reopen", time.Hour)
	resumed, err := svc.Claim(t.Context(), "worker", time.Minute)
	if err != nil || resumed == nil || resumed.ID != "job-answer-reopen" {
		t.Fatalf("claim after reopen = %+v, %v; want the answered job", resumed, err)
	}
}

// TestCancelQueuedJobWithPendingAnswerKeepsEvidence proves cancellation stays
// possible and is the explicit discard: the Job never runs, but the answer and
// its attribution remain readable.
func TestCancelQueuedJobWithPendingAnswerKeepsEvidence(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := jobs.NewDelegateJobRepositorySQLite(first.DB)
	svc := jobs.NewService(repo).WithQueueTTL(30 * time.Minute)

	answered := answerPausedJob(t, repo, "job-answer-cancel")
	if _, err := svc.RequestCancellation(t.Context(), answered.ID, "no longer needed"); err != nil {
		t.Fatalf("cancel answered job: %v", err)
	}
	stored, err := svc.Get(t.Context(), answered.ID)
	if err != nil {
		t.Fatalf("get cancelled job: %v", err)
	}
	if stored.State != string(jobs.DelegateJobCancelled) {
		t.Fatalf("cancelled job = state %q, want cancelled", stored.State)
	}
	if stored.HumanAnswerPending {
		t.Fatal("cancelled job kept the pending answer marker")
	}
	if stored.UserAnswer != `["SQLite"]` || stored.AnswerCommandID == "" || stored.AnsweredBy != "tester" || stored.AnsweredAt.IsZero() {
		t.Fatalf("cancelled job lost evidence: answer=%q command=%q by=%q at=%v",
			stored.UserAnswer, stored.AnswerCommandID, stored.AnsweredBy, stored.AnsweredAt)
	}
}

// TestClaimConsumesPendingAnswerMarkerOnce pins the atomic consumption: the
// marker is gone in the same claim that returns the Job, and a later queue
// entry does not inherit the snapshot.
func TestClaimConsumesPendingAnswerMarkerOnce(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := jobs.NewDelegateJobRepositorySQLite(first.DB)
	svc := jobs.NewService(repo).WithQueueTTL(30 * time.Minute)

	answered := answerPausedJob(t, repo, "job-answer-marker")
	claimed, err := svc.Claim(t.Context(), "worker", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("claim: %+v, %v", claimed, err)
	}
	if !claimed.ResumedFromAnswer {
		t.Fatal("claim did not expose the pre-claim snapshot")
	}
	stored, err := svc.Get(t.Context(), answered.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if stored.HumanAnswerPending {
		t.Fatal("marker survived the claim")
	}

	enqueueJob(t, repo, "job-after-marker")
	next, err := svc.Claim(t.Context(), "worker", time.Minute)
	if err != nil || next == nil {
		t.Fatalf("claim next: %+v, %v", next, err)
	}
	if next.ResumedFromAnswer {
		t.Fatal("a fresh Job inherited the answer snapshot")
	}
}

// TestAnswerReplayAfterClaimStillReturnsAlreadyAnswered protects A38/ADR 0042:
// consuming the marker must not clear the answer command identity, so a replay
// after the claim is still classified as an applied command.
func TestAnswerReplayAfterClaimStillReturnsAlreadyAnswered(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := jobs.NewDelegateJobRepositorySQLite(first.DB)
	svc := jobs.NewService(repo)

	answerPausedJob(t, repo, "job-answer-replay")
	if claimed, err := svc.Claim(t.Context(), "worker", time.Minute); err != nil || claimed == nil {
		t.Fatalf("claim: %+v, %v", claimed, err)
	}
	err := jobs.AnswerCheckpoint(t.Context(), repo, jobs.AnswerInput{
		JobID: "job-answer-replay", Selections: []string{"SQLite"}, Surface: jobs.AnswerSurfaceCLI,
	}, "tester")
	if !errors.Is(err, jobs.ErrAlreadyAnswered) {
		t.Fatalf("replay after claim = %v, want ErrAlreadyAnswered", err)
	}
}

// TestExpireClearsPendingAnswerMarker keeps the administrative expiration
// explicit while preserving the answer evidence and the state invariant.
func TestExpireClearsPendingAnswerMarker(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := jobs.NewDelegateJobRepositorySQLite(first.DB)

	answered := answerPausedJob(t, repo, "job-answer-expire")
	if err := repo.Expire(t.Context(), answered.ID, "administrative expiration", time.Now().UTC()); err != nil {
		t.Fatalf("expire answered job: %v", err)
	}
	stored, err := repo.Get(t.Context(), answered.ID)
	if err != nil {
		t.Fatalf("get expired job: %v", err)
	}
	if stored.State != string(jobs.DelegateJobExpired) || stored.HumanAnswerPending {
		t.Fatalf("expired job = state %q marker %t, want expired without marker", stored.State, stored.HumanAnswerPending)
	}
	if stored.UserAnswer != `["SQLite"]` {
		t.Fatalf("expiration lost the answer: %q", stored.UserAnswer)
	}
}
