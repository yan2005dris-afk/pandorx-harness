package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// openTwoConnections returns two independent SQLite handles over the same
// workspace database, so a test can simulate two workers in different processes.
func openTwoConnections(t *testing.T) (*platsqlite.DB, *platsqlite.DB) {
	t.Helper()
	path := newTestDBPath(t)
	first, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close() })
	second, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.Close() })
	return first, second
}

func enqueueJob(t *testing.T, repo *projectsqlite.DelegateJobRepositorySQLite, id string) {
	t.Helper()
	if err := repo.Enqueue(context.Background(), &project.DelegateJob{
		ID: id, Role: "implementer", Provider: "mock", Model: "m", Task: "task " + id,
	}); err != nil {
		t.Fatalf("enqueue %s: %v", id, err)
	}
}

func TestAttemptLifecycleStoresEffectiveMetadataWithoutExecutionContent(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	ctx := context.Background()
	enqueueJob(t, repo, "job-attempt-lifecycle")
	claimed, err := repo.Claim(ctx, "worker-lifecycle", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	lease := leaseOf(claimed)
	var state string
	var provider, model sql.NullString
	if err := first.QueryRowContext(ctx, `SELECT state, provider, model FROM delegation_attempts WHERE id = ?`, lease.AttemptID).Scan(&state, &provider, &model); err != nil {
		t.Fatal(err)
	}
	if state != string(project.DelegateAttemptClaimed) || provider.Valid || model.Valid {
		t.Fatalf("claim snapshot = state %q provider %v model %v; want claimed with unresolved provider/model", state, provider, model)
	}
	startedAt := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	if err := repo.StartAttempt(ctx, lease, startedAt); err != nil {
		t.Fatal(err)
	}
	lease.Provider, lease.Model = "resolved-provider", "resolved-model"
	finishedAt := startedAt.Add(time.Minute)
	if err := repo.Complete(ctx, lease, "lineage-lifecycle", "step-lifecycle", "private output", finishedAt); err != nil {
		t.Fatal(err)
	}
	var attemptNumber, generation int64
	var claimedBy, resultCode, lineageID, stepID string
	var errorCode sql.NullString
	var storedStart, storedFinish time.Time
	if err := first.QueryRowContext(ctx, `SELECT attempt_number, lease_generation, claimed_by, provider, model, state,
		started_at, finished_at, result_code, error_code, lineage_id, step_id
		FROM delegation_attempts WHERE id = ?`, lease.AttemptID).Scan(
		&attemptNumber, &generation, &claimedBy, &provider, &model, &state, &storedStart, &storedFinish,
		&resultCode, &errorCode, &lineageID, &stepID); err != nil {
		t.Fatal(err)
	}
	if attemptNumber != 1 || generation != 1 || claimedBy != "worker-lifecycle" || provider.String != lease.Provider || model.String != lease.Model ||
		state != string(project.DelegateAttemptSucceeded) || !storedStart.Equal(startedAt) || !storedFinish.Equal(finishedAt) ||
		resultCode != "succeeded" || errorCode.Valid || lineageID != "lineage-lifecycle" || stepID != "step-lifecycle" {
		t.Fatalf("stored attempt lifecycle: number=%d generation=%d owner=%q provider/model=%v/%v state=%q start/finish=%v/%v result/error=%q/%v lineage/step=%q/%q",
			attemptNumber, generation, claimedBy, provider, model, state, storedStart, storedFinish, resultCode, errorCode, lineageID, stepID)
	}
	columns := columnNamesForTable(t, first.DB, "delegation_attempts")
	for _, forbidden := range []string{"task", "question", "user_answer", "output", "error", "logs"} {
		for _, column := range columns {
			if column == forbidden {
				t.Fatalf("attempt schema contains execution content field %q: %v", forbidden, columns)
			}
		}
	}
}

func TestAttemptFailureStoresSanitizedCodeOnly(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	ctx := context.Background()
	enqueueJob(t, repo, "job-attempt-failure")
	claimed, err := repo.Claim(ctx, "worker-failure", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	lease := leaseOf(claimed)
	if err := repo.StartAttempt(ctx, lease, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	lease.Provider, lease.Model = "resolved-provider", "resolved-model"
	if err := repo.FailProvider(ctx, lease, "lineage-failed", "provider_unavailable", "sensitive provider failure", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	var state, provider, model, resultCode, errorCode, lineageID string
	if err := first.QueryRowContext(ctx, `SELECT state, provider, model, result_code, error_code, lineage_id
		FROM delegation_attempts WHERE id = ?`, lease.AttemptID).Scan(&state, &provider, &model, &resultCode, &errorCode, &lineageID); err != nil {
		t.Fatal(err)
	}
	if state != string(project.DelegateAttemptFailed) || provider != lease.Provider || model != lease.Model ||
		resultCode != "provider_unavailable" || errorCode != "provider_unavailable" || lineageID != "lineage-failed" {
		t.Fatalf("stored failed attempt = state=%q provider/model=%q/%q result/error=%q/%q lineage=%q",
			state, provider, model, resultCode, errorCode, lineageID)
	}
	columns := columnNamesForTable(t, first.DB, "delegation_attempts")
	for _, column := range columns {
		if column == "error" || column == "error_message" {
			t.Fatalf("attempt schema stores raw error field %q", column)
		}
	}
}

func TestListAttemptsReturnsOrderedHistoryAndRejectsUnknownJob(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	ctx := context.Background()
	enqueueJob(t, repo, "job-attempt-history-read")
	legacyAttempts, err := repo.ListAttempts(ctx, "job-attempt-history-read")
	if err != nil || len(legacyAttempts) != 0 {
		t.Fatalf("history before first claim = %v, %v; want empty history", legacyAttempts, err)
	}
	initial, err := repo.Claim(ctx, "worker-history-a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.StartAttempt(ctx, leaseOf(initial), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := repo.PauseNeedsInput(ctx, leaseOf(initial), "private question", "lineage-history", "step-history"); err != nil {
		t.Fatal(err)
	}
	if err := repo.ResumeWithAnswer(ctx, initial.ID, "private answer"); err != nil {
		t.Fatal(err)
	}
	resumed, err := repo.Claim(ctx, "worker-history-b", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	attempts, err := repo.ListAttempts(ctx, initial.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 2 || attempts[0].ID != initial.AttemptID || attempts[0].Number != 1 ||
		attempts[0].State != project.DelegateAttemptPaused || attempts[0].LineageID != "lineage-history" ||
		attempts[0].StepID != "step-history" || attempts[0].StartedAt == nil || attempts[0].FinishedAt == nil ||
		attempts[1].ID != resumed.AttemptID || attempts[1].Number != 2 || attempts[1].State != project.DelegateAttemptClaimed {
		t.Fatalf("attempt history = %+v", attempts)
	}
	if _, err := repo.ListAttempts(ctx, "missing-attempt-history-job"); !errors.Is(err, delegate_jobs.ErrNotFound) {
		t.Fatalf("ListAttempts unknown job = %v, want ErrNotFound", err)
	}
}

// TestTwoWorkersClaimTheSameJobOnce is S7.1: concurrent claims over independent
// connections must produce exactly one winner.
func TestTwoWorkersClaimTheSameJobOnce(t *testing.T) {
	first, second := openTwoConnections(t)
	repoA := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	repoB := projectsqlite.NewDelegateJobRepositorySQLite(second.DB)
	enqueueJob(t, repoA, "job-race")

	type result struct {
		job *project.DelegateJob
		err error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for _, repo := range []*projectsqlite.DelegateJobRepositorySQLite{repoA, repoB} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			job, err := repo.Claim(context.Background(), "worker", time.Minute)
			results <- result{job, err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	winners := 0
	var winner *project.DelegateJob
	for res := range results {
		switch {
		case res.err == nil && res.job != nil:
			winners++
			winner = res.job
		case errors.Is(res.err, delegate_jobs.ErrNoQueuedJob):
		default:
			t.Fatalf("unexpected claim result: %+v, %v", res.job, res.err)
		}
	}
	if winners != 1 {
		t.Fatalf("winners = %d, want exactly 1", winners)
	}
	if winner == nil || winner.AttemptID == "" {
		t.Fatalf("winning claim did not expose attempt identity: %+v", winner)
	}
	var attempts int
	if err := first.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM delegation_attempts WHERE job_id = ?`, "job-race").Scan(&attempts); err != nil {
		t.Fatalf("count attempts after claim race: %v", err)
	}
	if attempts != 1 {
		t.Fatalf("attempts after two-connection race = %d, want 1", attempts)
	}
}

func TestClaimAttemptsPersistAcrossReclaimAndResume(t *testing.T) {
	first, second := openTwoConnections(t)
	repoA := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	repoB := projectsqlite.NewDelegateJobRepositorySQLite(second.DB)
	ctx := context.Background()
	enqueueJob(t, repoA, "job-attempt-history")

	initial, err := repoA.Claim(ctx, "worker-A", time.Minute)
	if err != nil {
		t.Fatalf("initial claim: %v", err)
	}
	if initial.AttemptID == "" || initial.LeaseGeneration != 1 {
		t.Fatalf("initial claim identity/generation = %q/%d", initial.AttemptID, initial.LeaseGeneration)
	}
	if err := repoA.Heartbeat(ctx, leaseOf(initial), time.Now().UTC().Add(-time.Hour)); err != nil {
		t.Fatalf("expire initial lease: %v", err)
	}

	reclaimed, err := repoB.Claim(ctx, "worker-B", time.Minute)
	if err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if !reclaimed.Recovered || reclaimed.LeaseGeneration != 2 || reclaimed.AttemptID == "" || reclaimed.AttemptID == initial.AttemptID {
		t.Fatalf("reclaim did not create a new attempt: initial=%+v reclaimed=%+v", initial, reclaimed)
	}
	if err := repoB.PauseNeedsInput(ctx, leaseOf(reclaimed), "continue?", "lineage", "step"); err != nil {
		t.Fatalf("pause for human input: %v", err)
	}
	if err := repoA.ResumeWithAnswer(ctx, reclaimed.ID, "continue"); err != nil {
		t.Fatalf("resume with answer: %v", err)
	}

	resumed, err := repoA.Claim(ctx, "worker-C", time.Minute)
	if err != nil {
		t.Fatalf("claim after resume: %v", err)
	}
	if resumed.Recovered || resumed.LeaseGeneration != 3 || resumed.AttemptID == "" || resumed.AttemptID == reclaimed.AttemptID || resumed.AttemptID == initial.AttemptID {
		t.Fatalf("resume claim did not create a distinct attempt: resumed=%+v", resumed)
	}

	rows, err := first.QueryContext(ctx, `SELECT id, attempt_number, lease_generation, claimed_by, claimed_at,
		provider, model, state, started_at, finished_at
		FROM delegation_attempts WHERE job_id = ? ORDER BY attempt_number`, "job-attempt-history")
	if err != nil {
		t.Fatalf("query attempt history: %v", err)
	}
	defer rows.Close()
	wantIDs := []string{initial.AttemptID, reclaimed.AttemptID, resumed.AttemptID}
	wantOwners := []string{"worker-A", "worker-B", "worker-C"}
	wantStates := []string{string(project.DelegateAttemptLeaseLost), string(project.DelegateAttemptPaused), string(project.DelegateAttemptClaimed)}
	for i := range wantIDs {
		var id, owner, state string
		var provider, model sql.NullString
		var number, generation int64
		var claimedAt time.Time
		var startedAt, finishedAt sql.NullTime
		if !rows.Next() {
			t.Fatalf("attempt history ended at %d: %v", i, rows.Err())
		}
		if err := rows.Scan(&id, &number, &generation, &owner, &claimedAt, &provider, &model, &state, &startedAt, &finishedAt); err != nil {
			t.Fatalf("scan attempt %d: %v", i, err)
		}
		if id != wantIDs[i] || number != int64(i+1) || generation != int64(i+1) || owner != wantOwners[i] ||
			claimedAt.IsZero() || provider.Valid || model.Valid || state != wantStates[i] || startedAt.Valid || (i < 2 && !finishedAt.Valid) || (i == 2 && finishedAt.Valid) {
			t.Fatalf("attempt %d = id %q number %d generation %d owner %q claimed_at %v provider/model=%q/%q state=%q started/finished=%v/%v",
				i, id, number, generation, owner, claimedAt, provider.String, model.String, state, startedAt, finishedAt)
		}
	}
	if rows.Next() {
		t.Fatal("unexpected extra attempt row")
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate attempt history: %v", err)
	}
}

func TestClaimAttemptInsertFailureRollsBackJobAndEvent(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	ctx := context.Background()
	enqueueJob(t, repo, "job-attempt-rollback")
	if _, err := first.ExecContext(ctx, `CREATE TRIGGER reject_attempt_insert
		BEFORE INSERT ON delegation_attempts BEGIN SELECT RAISE(ABORT, 'injected attempt failure'); END`); err != nil {
		t.Fatalf("install attempt failure trigger: %v", err)
	}
	claimed, err := repo.Claim(ctx, "worker", time.Minute)
	if err == nil || claimed != nil {
		t.Fatalf("claim with failed attempt insert = (%+v, %v), want error and no job", claimed, err)
	}
	stored, err := repo.Get(ctx, "job-attempt-rollback")
	if err != nil {
		t.Fatalf("read job after rollback: %v", err)
	}
	if stored.State != string(project.DelegateJobQueued) || stored.LeaseGeneration != 0 || stored.ClaimedBy != "" {
		t.Fatalf("claim mutation survived rollback: %+v", stored)
	}
	var attempts int
	if err := first.QueryRowContext(ctx, `SELECT COUNT(*) FROM delegation_attempts WHERE job_id = ?`, stored.ID).Scan(&attempts); err != nil {
		t.Fatalf("count attempts after rollback: %v", err)
	}
	if attempts != 0 {
		t.Fatalf("attempts after rollback = %d, want 0", attempts)
	}
	events, err := repo.ListJobEvents(ctx, stored.ID, 0, 10)
	if err != nil {
		t.Fatalf("list events after rollback: %v", err)
	}
	if len(events) != 1 || events[0].CauseCode != project.JobEventCauseCreated {
		t.Fatalf("claim event survived rollback: %+v", events)
	}
}

func TestClaimEventInsertFailureRollsBackAttemptAndJob(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	ctx := context.Background()
	enqueueJob(t, repo, "job-event-rollback")
	if _, err := first.ExecContext(ctx, `CREATE TRIGGER reject_claim_event
		BEFORE INSERT ON delegation_group_events WHEN NEW.cause_code = 'claimed'
		BEGIN SELECT RAISE(ABORT, 'injected claim event failure'); END`); err != nil {
		t.Fatalf("install event failure trigger: %v", err)
	}
	claimed, err := repo.Claim(ctx, "worker", time.Minute)
	if err == nil || claimed != nil {
		t.Fatalf("claim with failed event insert = (%+v, %v), want error and no job", claimed, err)
	}
	stored, err := repo.Get(ctx, "job-event-rollback")
	if err != nil {
		t.Fatalf("read job after event rollback: %v", err)
	}
	if stored.State != string(project.DelegateJobQueued) || stored.LeaseGeneration != 0 || stored.ClaimedBy != "" {
		t.Fatalf("claim mutation survived event rollback: %+v", stored)
	}
	var attempts int
	if err := first.QueryRowContext(ctx, `SELECT COUNT(*) FROM delegation_attempts WHERE job_id = ?`, stored.ID).Scan(&attempts); err != nil {
		t.Fatalf("count attempts after event rollback: %v", err)
	}
	if attempts != 0 {
		t.Fatalf("attempts after event rollback = %d, want 0", attempts)
	}
	events, err := repo.ListJobEvents(ctx, stored.ID, 0, 10)
	if err != nil {
		t.Fatalf("list events after event rollback: %v", err)
	}
	if len(events) != 1 || events[0].CauseCode != project.JobEventCauseCreated {
		t.Fatalf("claim event survived rollback: %+v", events)
	}
}

// TestLostLeaseCannotWrite is S1.5: after another worker reclaims an expired
// lease, the old worker cannot complete, fail or renew the job.
func TestLostLeaseCannotWrite(t *testing.T) {
	first, second := openTwoConnections(t)
	repoA := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	repoB := projectsqlite.NewDelegateJobRepositorySQLite(second.DB)
	ctx := context.Background()
	enqueueJob(t, repoA, "job-fence")

	claimedA, err := repoA.Claim(ctx, "worker-A", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	// Put A's lease in the past (the heartbeat predicate checks the old value).
	if err := repoA.Heartbeat(ctx, leaseOf(claimedA), time.Now().UTC().Add(-time.Hour)); err != nil {
		t.Fatalf("expire lease: %v", err)
	}
	claimedB, err := repoB.Claim(ctx, "worker-B", time.Minute)
	if err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if claimedB.LeaseGeneration <= claimedA.LeaseGeneration {
		t.Fatalf("generation did not grow: A=%d B=%d", claimedA.LeaseGeneration, claimedB.LeaseGeneration)
	}

	old := leaseOf(claimedA)
	now := time.Now().UTC()
	if err := repoA.Complete(ctx, old, "lin-old", "step-old", "stale", now); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("complete with lost lease = %v, want ErrLeaseLost", err)
	}
	if err := repoA.Fail(ctx, old, "stale", now); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("fail with lost lease = %v, want ErrLeaseLost", err)
	}
	if err := repoA.FailProvider(ctx, old, "lin-old", "code", "stale", now); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("fail provider with lost lease = %v, want ErrLeaseLost", err)
	}
	if err := repoA.Heartbeat(ctx, old, now.Add(time.Minute)); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("heartbeat with lost lease = %v, want ErrLeaseLost", err)
	}
	if err := repoA.ExpireClaimed(ctx, old, "stale", now); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("expire with lost lease = %v, want ErrLeaseLost", err)
	}

	current, err := repoB.Get(ctx, claimedB.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.State != string(project.DelegateJobRunning) || current.ClaimedBy != "worker-B" || current.Output != "" {
		t.Fatalf("the old worker mutated the new execution: %+v", current)
	}
}

func TestVerifyLeaseChecksOwnershipWithoutRenewing(t *testing.T) {
	first, second := openTwoConnections(t)
	repoA := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	repoB := projectsqlite.NewDelegateJobRepositorySQLite(second.DB)
	ctx := context.Background()
	enqueueJob(t, repoA, "job-verify-lease")

	claimedA, err := repoA.Claim(ctx, "worker-A", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	leaseA := leaseOf(claimedA)
	service := delegate_jobs.NewService(repoA)
	before, err := repoA.Get(ctx, claimedA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.VerifyLease(ctx, leaseA); err != nil {
		t.Fatalf("verify owned lease: %v", err)
	}
	after, err := repoA.Get(ctx, claimedA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !after.LeaseExpiresAt.Equal(before.LeaseExpiresAt) || !after.HeartbeatAt.Equal(before.HeartbeatAt) {
		t.Fatalf("verification renewed lease: before expiry/heartbeat=%v/%v after=%v/%v", before.LeaseExpiresAt, before.HeartbeatAt, after.LeaseExpiresAt, after.HeartbeatAt)
	}

	wrongWorker := leaseA
	wrongWorker.WorkerID = "worker-other"
	if err := service.VerifyLease(ctx, wrongWorker); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("verify wrong worker = %v, want ErrLeaseLost", err)
	}
	wrongGeneration := leaseA
	wrongGeneration.Generation++
	if err := service.VerifyLease(ctx, wrongGeneration); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("verify wrong generation = %v, want ErrLeaseLost", err)
	}
	if err := repoA.Heartbeat(ctx, leaseA, time.Now().UTC().Add(-time.Hour)); err != nil {
		t.Fatalf("expire lease: %v", err)
	}
	if err := service.VerifyLease(ctx, leaseA); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("verify expired lease = %v, want ErrLeaseLost", err)
	}
	claimedB, err := repoB.Claim(ctx, "worker-B", time.Minute)
	if err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if claimedB.LeaseGeneration <= leaseA.Generation {
		t.Fatalf("generation did not advance: old=%d new=%d", leaseA.Generation, claimedB.LeaseGeneration)
	}
	if err := service.VerifyLease(ctx, leaseA); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("verify reclaimed lease = %v, want ErrLeaseLost", err)
	}
}

// TestTerminalJobIsNotRewritten is S7.3: a lease from a finished execution
// cannot change the terminal state.
func TestTerminalJobIsNotRewritten(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	ctx := context.Background()
	enqueueJob(t, repo, "job-terminal")
	claimed, err := repo.Claim(ctx, "worker-A", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	lease := leaseOf(claimed)
	if err := repo.Complete(ctx, lease, "lin", "step", "done", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := repo.Fail(ctx, lease, "late", time.Now().UTC()); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("fail on terminal job = %v, want ErrLeaseLost", err)
	}
	got, err := repo.Get(ctx, claimed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != string(project.DelegateJobDone) || got.Output != "done" {
		t.Fatalf("terminal state was rewritten: %+v", got)
	}
}
