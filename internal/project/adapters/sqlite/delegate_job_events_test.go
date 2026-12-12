package sqlite_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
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
	if err := repo.Complete(ctx, delegate_jobs.Lease{JobID: claimed.ID, WorkerID: claimed.ClaimedBy, Generation: claimed.LeaseGeneration}, "lineage", "step", "secret output", time.Now()); err != nil {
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
	err = repo.Complete(ctx, delegate_jobs.Lease{JobID: claimed.ID, WorkerID: claimed.ClaimedBy, Generation: claimed.LeaseGeneration}, "l", "s", "output", time.Now())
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
	queued, err := repo.RequestCancellation(ctx, "cancel-queued")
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
	requested, err := repo.RequestCancellation(ctx, claimed.ID)
	if err != nil || requested.State != project.DelegateJobCancelling || !requested.Changed || requested.AttemptID != claimed.AttemptID || requested.LeaseGeneration != claimed.LeaseGeneration {
		t.Fatalf("running cancellation = %+v, %v; claimed=%+v", requested, err, claimed)
	}
	repeated, err := repo.RequestCancellation(ctx, claimed.ID)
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
	if _, err := repoA.RequestCancellation(ctx, "cancel-rollback"); err == nil {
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
		_, err := repoB.RequestCancellation(ctx, claimed.ID)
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
