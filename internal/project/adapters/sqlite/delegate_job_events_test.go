package sqlite_test

import (
	"bufio"
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	moderncsqlite "modernc.org/sqlite"
)

func TestJobEventsAreOrderedAndExcludeJobContent(t *testing.T) {
	db, err := platsqlite.Open(filepath.Join(t.TempDir(), "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	job := &project.DelegateJob{ID: "event-job", Role: "implementer", Task: "secret prompt", State: "queued", GroupID: "event-group"}
	if err := repo.Enqueue(ctx, job); err != nil {
		t.Fatal(err)
	}
	claimed, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Complete(ctx, leaseOf(claimed), "lineage", "step", "secret output", time.Now()); err != nil {
		t.Fatal(err)
	}
	events, err := repo.ListJobEvents(ctx, job.ID, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].CauseCode != project.JobEventCauseCreated || events[1].CauseCode != project.JobEventCauseClaimed {
		t.Fatalf("first page: %+v", events)
	}
	if events[0].Cursor >= events[1].Cursor || events[1].FromState != "queued" || events[1].State != "running" {
		t.Fatalf("bad ordering/transition: %+v", events)
	}
	page2, err := repo.ListJobEvents(ctx, job.ID, events[1].Cursor, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page2) != 1 || page2[0].FromState != "running" || page2[0].State != "done" {
		t.Fatalf("second page: %+v", page2)
	}
	groupEvents, err := repo.ListGroupEvents(ctx, job.GroupID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(groupEvents) != 3 || groupEvents[0].Kind != project.GroupEventJobState || groupEvents[2].State != "done" {
		t.Fatalf("shared group feed: %+v", groupEvents)
	}
	encoded, err := json.Marshal(append(events, page2...))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "secret prompt") || strings.Contains(string(encoded), "secret output") {
		t.Fatalf("sensitive job content in events: %s", encoded)
	}
}

func TestJobEventPaginationResumesAfterReopenAndFiltersByJob(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pagination.db")
	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	firstJob := &project.DelegateJob{ID: "first-job", Role: "implementer", Task: "first", State: "queued"}
	secondJob := &project.DelegateJob{ID: "second-job", Role: "implementer", Task: "second", State: "queued"}
	if err := repo.Enqueue(ctx, firstJob); err != nil {
		t.Fatal(err)
	}
	if err := repo.Enqueue(ctx, secondJob); err != nil {
		t.Fatal(err)
	}
	firstClaim, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Claim(ctx, "worker", time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := repo.Complete(ctx, leaseOf(firstClaim), "lineage", "step", "output", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	firstPage, err := repo.ListJobEvents(ctx, firstJob.ID, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(firstPage) != 2 || firstPage[0].Cursor >= firstPage[1].Cursor {
		t.Fatalf("first page = %+v, want two ascending events", firstPage)
	}
	if firstPage[1].Cursor-firstPage[0].Cursor <= 1 {
		t.Fatalf("job event cursors = %d, %d; want a gap from another job in the shared feed", firstPage[0].Cursor, firstPage[1].Cursor)
	}
	lastCursor := firstPage[len(firstPage)-1].Cursor
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = platsqlite.OpenReadWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo = projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	retained, err := repo.ListJobEvents(ctx, firstJob.ID, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(retained) != 1 || retained[0].Cursor != firstPage[0].Cursor {
		t.Fatalf("oldest event after reopen = %+v, want retained cursor %d", retained, firstPage[0].Cursor)
	}

	secondPage, err := repo.ListJobEvents(ctx, firstJob.ID, lastCursor, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(secondPage) != 1 || secondPage[0].Cursor <= lastCursor || secondPage[0].State != string(project.DelegateJobDone) {
		t.Fatalf("second page after cursor %d = %+v, want the later completion event only", lastCursor, secondPage)
	}
	allEvents, err := repo.ListJobEvents(ctx, firstJob.ID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(allEvents) != 3 {
		t.Fatalf("events for first job = %+v, want its create, claim, and completion events", allEvents)
	}
	for i, event := range allEvents {
		if event.JobID != firstJob.ID {
			t.Fatalf("event %d belongs to %q, want only %q", i, event.JobID, firstJob.ID)
		}
		if i > 0 && allEvents[i-1].Cursor >= event.Cursor {
			t.Fatalf("events are not strictly ascending: %+v", allEvents)
		}
	}
	if allEvents[0].Cursor != retained[0].Cursor || allEvents[2].Cursor != secondPage[0].Cursor {
		t.Fatalf("pagination duplicated or skipped events: retained=%+v first=%+v second=%+v", retained, firstPage, secondPage)
	}
	if allEvents[1].Cursor != firstPage[1].Cursor {
		t.Fatalf("first page after reconnection = %+v, want the original second event at cursor %d", allEvents, firstPage[1].Cursor)
	}
}

func TestJobEventAppendFailureRollsBackTransition(t *testing.T) {
	db, err := platsqlite.Open(filepath.Join(t.TempDir(), "rollback.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	if err := repo.Enqueue(ctx, &project.DelegateJob{ID: "rollback-job", Role: "implementer", Task: "task", State: "queued"}); err != nil {
		t.Fatal(err)
	}
	claimed, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER reject_lifecycle_event BEFORE INSERT ON delegation_group_events WHEN NEW.kind='job_state' BEGIN SELECT RAISE(ABORT, 'injected append failure'); END`); err != nil {
		t.Fatal(err)
	}
	err = repo.Complete(ctx, leaseOf(claimed), "l", "s", "output", time.Now())
	if err == nil {
		t.Fatal("Complete succeeded despite event append failure")
	}
	stored, err := repo.Get(ctx, claimed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.State != "running" || stored.Output != "" {
		t.Fatalf("transition was not rolled back: %+v", stored)
	}
	var attemptState string
	if err := db.QueryRow(`SELECT state FROM delegation_attempts WHERE id = ?`, claimed.AttemptID).Scan(&attemptState); err != nil {
		t.Fatal(err)
	}
	if attemptState != string(project.DelegateAttemptClaimed) {
		t.Fatalf("attempt transition survived event rollback: state=%q", attemptState)
	}
	events, err := repo.ListJobEvents(ctx, claimed.ID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("events after rollback = %d, want create and claim", len(events))
	}
}

func TestConcurrentConnectionsAppendOnlyWinningClaim(t *testing.T) {
	path := filepath.Join(t.TempDir(), "race.db")
	db1, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db1.Close()
	db2, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	r1, r2 := projectsqlite.NewDelegateJobRepositorySQLite(db1.DB), projectsqlite.NewDelegateJobRepositorySQLite(db2.DB)
	ctx := context.Background()
	if err := r1.Enqueue(ctx, &project.DelegateJob{ID: "race-job", Role: "implementer", Task: "task", State: "queued"}); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	for i, repo := range []*projectsqlite.DelegateJobRepositorySQLite{r1, r2} {
		go func(i int, repo *projectsqlite.DelegateJobRepositorySQLite) {
			<-start
			_, err := repo.Claim(ctx, string(rune('a'+i)), time.Minute)
			errs <- err
		}(i, repo)
	}
	close(start)
	winners := 0
	for range 2 {
		if err := <-errs; err == nil {
			winners++
		} else if !errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
			t.Fatalf("claim: %v", err)
		}
	}
	if winners != 1 {
		t.Fatalf("winning claims=%d, want 1", winners)
	}
	events, err := r1.ListJobEvents(ctx, "race-job", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[1].CauseCode != project.JobEventCauseClaimed {
		t.Fatalf("journal contains losing claim: %+v", events)
	}
}

func TestCancellationTransitionsAreDurableIdempotentAndAttemptFenced(t *testing.T) {
	db, err := platsqlite.Open(filepath.Join(t.TempDir(), "cancel.db"))
	cancellationTestNoError(t, err)
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	cancellationTestNoError(t, repo.Enqueue(ctx, &project.DelegateJob{ID: "cancel-queued", Role: "implementer", Task: "queued"}))
	queued, err := repo.RequestCancellation(ctx, "cancel-queued", "")
	if err != nil || queued.State != project.DelegateJobCancelled || !queued.Changed {
		t.Fatalf("queued cancellation = %+v, %v", queued, err)
	}
	queuedEvents, err := repo.ListJobEvents(ctx, "cancel-queued", 0, 10)
	if err != nil || len(queuedEvents) != 2 || queuedEvents[1].CauseCode != project.JobEventCauseCancellationRequested {
		t.Fatalf("queued cancellation journal = %+v, %v", queuedEvents, err)
	}
	cancellationTestNoError(t, repo.Enqueue(ctx, &project.DelegateJob{ID: "cancel-running", Role: "implementer", Task: "running"}))
	claimed, err := repo.Claim(ctx, "worker", time.Minute)
	cancellationTestNoError(t, err)
	lease := delegate_jobs.Lease{JobID: claimed.ID, WorkerID: claimed.ClaimedBy, Generation: claimed.LeaseGeneration, AttemptID: claimed.AttemptID}
	requested, err := repo.RequestCancellation(ctx, claimed.ID, "")
	if err != nil || requested.State != project.DelegateJobCancelling || !requested.Changed || requested.AttemptID != claimed.AttemptID || requested.LeaseGeneration != claimed.LeaseGeneration {
		t.Fatalf("running cancellation = %+v, %v; claimed=%+v", requested, err, claimed)
	}
	repeated, err := repo.RequestCancellation(ctx, claimed.ID, "")
	if err != nil || repeated.Changed {
		t.Fatalf("repeated running cancellation = %+v, %v", repeated, err)
	}
	events, err := repo.ListJobEvents(ctx, claimed.ID, 0, 10)
	if err != nil || len(events) != 3 || events[2].Actor != project.JobEventActorHuman || events[2].CauseCode != project.JobEventCauseCancellationRequested {
		t.Fatalf("running cancellation journal = %+v, %v", events, err)
	}
	if err := repo.Heartbeat(ctx, lease, time.Now().UTC().Add(time.Minute)); !errors.Is(err, delegate_jobs.ErrCancellationRequested) {
		t.Fatalf("heartbeat = %v, want cancellation requested", err)
	}
	stale := lease
	stale.AttemptID = "old-attempt"
	if err := repo.ConfirmCancellation(ctx, stale, "lineage", "step", "partial output", time.Now().UTC()); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("stale attempt confirmation = %v, want lease lost", err)
	}
	cancellationTestNoError(t, repo.ConfirmCancellation(ctx, lease, "lineage", "step", "partial output", time.Now().UTC()))
	got, err := repo.Get(ctx, claimed.ID)
	if err != nil || got.State != string(project.DelegateJobCancelled) || got.LineageID != "lineage" || got.StepID != "step" || got.Output != "partial output" {
		t.Fatalf("confirmed cancellation = %+v, %v", got, err)
	}
	if err := repo.Complete(ctx, lease, "wrong-lineage", "wrong-step", "wrong-output", time.Now().UTC()); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("stale completion = %v, want lease lost", err)
	}
	finalEvents, err := repo.ListJobEvents(ctx, claimed.ID, 0, 10)
	if err != nil || len(finalEvents) != 4 || finalEvents[3].State != string(project.DelegateJobCancelled) || finalEvents[3].CauseCode != project.JobEventCauseCancellationConfirmed {
		t.Fatalf("confirmed cancellation journal = %+v, %v", finalEvents, err)
	}
}

func cancellationTestNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestCancellationEventFailureRollsBackAndCompleteRaceHasOneWinner(t *testing.T) {
	first, second := openTwoConnections(t)
	repoA, repoB := projectsqlite.NewDelegateJobRepositorySQLite(first.DB), projectsqlite.NewDelegateJobRepositorySQLite(second.DB)
	ctx := context.Background()
	cancellationTestNoError(t, repoA.Enqueue(ctx, &project.DelegateJob{ID: "cancel-rollback", Role: "implementer", Task: "task"}))
	_, err := first.ExecContext(ctx, `CREATE TRIGGER reject_cancel_event BEFORE INSERT ON delegation_group_events WHEN NEW.cause_code = 'cancellation_requested' BEGIN SELECT RAISE(ABORT, 'reject cancellation'); END`)
	cancellationTestNoError(t, err)
	if _, err := repoA.RequestCancellation(ctx, "cancel-rollback", ""); err == nil {
		t.Fatal("cancellation succeeded despite event append failure")
	}
	unchanged, err := repoA.Get(ctx, "cancel-rollback")
	if err != nil || unchanged.State != string(project.DelegateJobQueued) {
		t.Fatalf("event failure did not roll back cancellation: %+v, %v", unchanged, err)
	}
	_, err = first.ExecContext(ctx, "DROP TRIGGER reject_cancel_event")
	cancellationTestNoError(t, err)
	cancellationTestNoError(t, repoA.Enqueue(ctx, &project.DelegateJob{ID: "cancel-complete-race", Role: "implementer", Task: "task"}))
	claimed, err := repoA.Claim(ctx, "worker", time.Minute)
	cancellationTestNoError(t, err)
	lease := delegate_jobs.Lease{JobID: claimed.ID, WorkerID: claimed.ClaimedBy, Generation: claimed.LeaseGeneration, AttemptID: claimed.AttemptID}
	start := make(chan struct{})
	requestResults, completeResults := make(chan error, 1), make(chan error, 1)
	go func() {
		<-start
		_, err := repoB.RequestCancellation(ctx, claimed.ID, "")
		requestResults <- err
	}()
	go func() {
		<-start
		completeResults <- repoA.Complete(ctx, lease, "lineage", "step", "output", time.Now().UTC())
	}()
	close(start)
	requestErr, completeErr := <-requestResults, <-completeResults
	got, err := repoA.Get(ctx, claimed.ID)
	cancellationTestNoError(t, err)
	if got.State == string(project.DelegateJobCancelling) {
		if requestErr != nil || !errors.Is(completeErr, delegate_jobs.ErrLeaseLost) {
			t.Fatalf("cancellation winner/complete fencing = %v / %v", requestErr, completeErr)
		}
	} else if got.State != string(project.DelegateJobDone) || !errors.Is(requestErr, delegate_jobs.ErrNotCancelable) || completeErr != nil {
		t.Fatalf("complete/cancel race state=%q results=%v/%v", got.State, requestErr, completeErr)
	}
}

const (
	a19CrashChildModeEnv  = "PANDORX_A19_CRASH_CHILD_MODE"
	a19CrashDBPathEnv     = "PANDORX_A19_CRASH_DB_PATH"
	a19CrashJobIDEnv      = "PANDORX_A19_CRASH_JOB_ID"
	a19CrashWorkerIDEnv   = "PANDORX_A19_CRASH_WORKER_ID"
	a19CrashGenerationEnv = "PANDORX_A19_CRASH_GENERATION"
	a19CrashAttemptIDEnv  = "PANDORX_A19_CRASH_ATTEMPT_ID"
	a19PauseBeforeEvent   = "pandorx_a19_pause_before_event"
	a19BeforeEventMarker  = "A19_BEFORE_EVENT"
	a19AfterCommitMarker  = "A19_AFTER_COMMIT"
	a19PrivateTask        = "A19_PRIVATE_TASK_SENTINEL"
	a19PrivateOutput      = "A19_PRIVATE_OUTPUT_SENTINEL"
)

func TestJobTransitionCrashRecovery(t *testing.T) {
	if mode := os.Getenv(a19CrashChildModeEnv); mode != "" {
		runA19CrashChild(t, mode)
		return
	}

	t.Run("termination before commit rolls back state and event", func(t *testing.T) {
		path, lease, lastCursor := prepareA19CrashJob(t, true)
		runA19CrashChildUntilKilled(t, "before-event", path, lease, a19BeforeEventMarker)

		db, err := platsqlite.OpenReadWrite(path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
		stored, err := repo.Get(context.Background(), lease.JobID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.State != string(project.DelegateJobRunning) || stored.Output != "" || stored.LineageID != "" {
			t.Fatalf("state after precommit termination = %+v, want unchanged running job", stored)
		}
		events, err := repo.ListJobEvents(context.Background(), lease.JobID, 0, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(events) != 2 || events[1].Cursor != lastCursor || events[1].State != string(project.DelegateJobRunning) {
			t.Fatalf("events after precommit termination = %+v, want only create and claim through cursor %d", events, lastCursor)
		}
	})

	t.Run("termination after commit preserves one complete event", func(t *testing.T) {
		path, lease, lastCursor := prepareA19CrashJob(t, false)
		runA19CrashChildUntilKilled(t, "after-commit", path, lease, a19AfterCommitMarker)

		db, err := platsqlite.OpenReadWrite(path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
		stored, err := repo.Get(context.Background(), lease.JobID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.State != string(project.DelegateJobDone) || stored.Output != a19PrivateOutput || stored.LineageID != "a19-lineage" || stored.StepID != "a19-step" || stored.FinishedAt.IsZero() {
			t.Fatalf("job after postcommit termination = %+v", stored)
		}
		events, err := repo.ListJobEvents(context.Background(), lease.JobID, 0, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(events) != 3 {
			t.Fatalf("events after postcommit termination = %d, want create, claim, and complete: %+v", len(events), events)
		}
		completed := events[2]
		if completed.Cursor <= lastCursor || completed.GroupID != "a19-crash-group" || completed.JobID != lease.JobID || completed.TicketID != "a19-ticket" ||
			completed.Kind != project.GroupEventJobState || completed.FromState != string(project.DelegateJobRunning) || completed.State != string(project.DelegateJobDone) ||
			completed.LineageID != "a19-lineage" || completed.Actor != project.JobEventActorWorker || completed.CauseCode != project.JobEventCauseCompleted ||
			completed.LeaseGeneration != lease.Generation || completed.CreatedAt.IsZero() {
			t.Fatalf("completed event metadata = %+v; prior cursor=%d", completed, lastCursor)
		}
		page, err := repo.ListJobEvents(context.Background(), lease.JobID, lastCursor, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) != 1 || page[0].Cursor != completed.Cursor || page[0].CauseCode != project.JobEventCauseCompleted {
			t.Fatalf("events after cursor %d = %+v, want only the completed transition", lastCursor, page)
		}
		encoded, err := json.Marshal(events)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), a19PrivateTask) || strings.Contains(string(encoded), a19PrivateOutput) {
			t.Fatalf("private job content in durable events: %s", encoded)
		}
	})
}

func prepareA19CrashJob(t *testing.T, pauseBeforeEvent bool) (string, delegate_jobs.Lease, int64) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "job-transition-crash.db")
	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	if err := repo.Enqueue(ctx, &project.DelegateJob{
		ID: "a19-crash-job", Role: "implementer", Task: a19PrivateTask,
		State: string(project.DelegateJobQueued), GroupID: "a19-crash-group", TicketID: "a19-ticket",
	}); err != nil {
		db.Close()
		t.Fatal(err)
	}
	claimed, err := repo.Claim(ctx, "a19-crash-worker", time.Hour)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	events, err := repo.ListJobEvents(ctx, claimed.ID, 0, 10)
	if err != nil || len(events) != 2 {
		db.Close()
		t.Fatalf("initial events = %+v, %v; want create and claim", events, err)
	}
	if pauseBeforeEvent {
		_, err := db.Exec(`CREATE TRIGGER a19_pause_completed_event BEFORE INSERT ON delegation_group_events
			WHEN NEW.job_id = 'a19-crash-job' AND NEW.cause_code = 'completed'
			BEGIN SELECT pandorx_a19_pause_before_event(); END`)
		if err != nil {
			db.Close()
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return path, leaseOf(claimed), events[1].Cursor
}

func runA19CrashChildUntilKilled(t *testing.T, mode, path string, lease delegate_jobs.Lease, marker string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestJobTransitionCrashRecovery$")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Env = append(os.Environ(),
		a19CrashChildModeEnv+"="+mode,
		a19CrashDBPathEnv+"="+path,
		a19CrashJobIDEnv+"="+lease.JobID,
		a19CrashWorkerIDEnv+"="+lease.WorkerID,
		a19CrashGenerationEnv+"="+strconv.FormatInt(lease.Generation, 10),
		a19CrashAttemptIDEnv+"="+lease.AttemptID,
	)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	markerRead := make(chan error, 1)
	go func() {
		line, err := bufio.NewReader(stdout).ReadString('\n')
		if err == nil && strings.TrimSpace(line) != marker {
			err = fmt.Errorf("unexpected child marker %q, want %q", strings.TrimSpace(line), marker)
		}
		markerRead <- err
	}()
	select {
	case err := <-markerRead:
		if err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			t.Fatalf("child did not reach %s: %v; stderr=%q", marker, err, stderr.String())
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("timed out waiting for child marker %s; stderr=%q", marker, stderr.String())
	}
	if err := cmd.Process.Kill(); err != nil {
		_ = cmd.Wait()
		t.Fatalf("kill child at %s: %v; stderr=%q", marker, err, stderr.String())
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("child exited normally; expected abrupt termination")
	} else {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("child wait after kill = %v, want process termination; stderr=%q", err, stderr.String())
		}
	}
}

func runA19CrashChild(t *testing.T, mode string) {
	t.Helper()
	if mode == "before-event" {
		if err := moderncsqlite.RegisterScalarFunction(a19PauseBeforeEvent, 0, func(_ *moderncsqlite.FunctionContext, _ []driver.Value) (driver.Value, error) {
			if _, err := fmt.Fprintln(os.Stdout, a19BeforeEventMarker); err != nil {
				return nil, err
			}
			select {}
		}); err != nil {
			t.Fatal(err)
		}
	} else if mode != "after-commit" {
		t.Fatalf("unknown crash child mode %q", mode)
	}
	path := os.Getenv(a19CrashDBPathEnv)
	generation, err := strconv.ParseInt(os.Getenv(a19CrashGenerationEnv), 10, 64)
	if err != nil {
		t.Fatalf("parse lease generation: %v", err)
	}
	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	lease := delegate_jobs.Lease{
		JobID: os.Getenv(a19CrashJobIDEnv), WorkerID: os.Getenv(a19CrashWorkerIDEnv), Generation: generation, AttemptID: os.Getenv(a19CrashAttemptIDEnv),
	}
	if err := repo.Complete(context.Background(), lease, "a19-lineage", "a19-step", a19PrivateOutput, time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if mode == "before-event" {
		t.Fatal("Complete returned without invoking the pre-event trigger")
	}
	if _, err := fmt.Fprintln(os.Stdout, a19AfterCommitMarker); err != nil {
		t.Fatal(err)
	}
	select {}
}
