package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestWatchTaskStatusEmitsOnlyChangesUntilTerminal(t *testing.T) {
	alive := &orchdelegation.JobHeartbeat{LeaseExpiresAt: time.Now().Add(time.Hour), Alive: true}
	frames := []orchdelegation.TaskStatusOutput{
		{JobID: "job-1", Status: "queued", ProgressPhase: "queued"},
		{JobID: "job-1", Status: "queued", ProgressPhase: "queued"}, // no change: no event
		{JobID: "job-1", Status: "running", ProgressPhase: "running", Heartbeat: alive, LastActivity: "▸ edit"},
		{JobID: "job-1", Status: "running", ProgressPhase: "running", Heartbeat: alive, LastActivity: "▸ go test"},
		{JobID: "job-1", Status: "done", ProgressPhase: "completed", Review: "approved", LastActivity: "▸ go test"},
	}
	i := 0
	load := func(context.Context) (orchdelegation.TaskStatusOutput, error) {
		f := frames[min(i, len(frames)-1)]
		i++
		return f, nil
	}
	wake := make(chan struct{}, len(frames))
	for range frames {
		wake <- struct{}{}
	}
	var events []statusEvent
	final, err := watchTaskStatus(context.Background(), load, wake, time.Hour, func(e statusEvent) { events = append(events, e) })
	if err != nil {
		t.Fatal(err)
	}
	if final.Status != "done" {
		t.Fatalf("final = %q", final.Status)
	}
	if len(events) != 4 {
		t.Fatalf("events = %d (%+v), want 4: queued, running, new activity, done", len(events), events)
	}
	if events[2].Activity != "▸ go test" || events[3].Review != "approved" || events[1].HeartbeatAlive == nil || !*events[1].HeartbeatAlive {
		t.Fatalf("events = %+v", events)
	}
}

func TestWatchTaskStatusStopsOnALostHeartbeat(t *testing.T) {
	dead := &orchdelegation.JobHeartbeat{LeaseExpiresAt: time.Now().Add(-time.Minute), Alive: false}
	load := func(context.Context) (orchdelegation.TaskStatusOutput, error) {
		return orchdelegation.TaskStatusOutput{JobID: "job-1", Status: "running", Heartbeat: dead}, nil
	}
	_, err := watchTaskStatus(context.Background(), load, make(chan struct{}), time.Hour, func(statusEvent) {})
	if !errors.Is(err, errWorkerLost) {
		t.Fatalf("err = %v, want errWorkerLost", err)
	}
}

func TestWatchTaskStatusReturnsAtHumanCheckpoints(t *testing.T) {
	for _, state := range []string{"needs_input", "awaiting_review_approval"} {
		t.Run(state, func(t *testing.T) {
			load := func(context.Context) (orchdelegation.TaskStatusOutput, error) {
				return orchdelegation.TaskStatusOutput{JobID: "job-1", Status: state}, nil
			}
			var events []statusEvent
			final, err := watchTaskStatus(context.Background(), load, make(chan struct{}), time.Hour,
				func(event statusEvent) { events = append(events, event) })
			if err != nil {
				t.Fatalf("watch checkpoint: %v", err)
			}
			if final.Status != state || len(events) != 1 || events[0].State != state {
				t.Fatalf("final = %+v, events = %+v", final, events)
			}
		})
	}
}

func TestWatchTaskStatusRechecksOnTheTickWithoutWrites(t *testing.T) {
	calls := 0
	load := func(context.Context) (orchdelegation.TaskStatusOutput, error) {
		calls++
		if calls < 3 {
			return orchdelegation.TaskStatusOutput{JobID: "job-1", Status: "running"}, nil
		}
		return orchdelegation.TaskStatusOutput{JobID: "job-1", Status: "failed"}, nil
	}
	_, err := watchTaskStatus(context.Background(), load, make(chan struct{}), 5*time.Millisecond, func(statusEvent) {})
	if err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("err = %v, want the failed state", err)
	}
}

func TestWatchTaskStatusHonoursCancellationWhileWaiting(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	loaded := make(chan struct{}, 1)
	load := func(context.Context) (orchdelegation.TaskStatusOutput, error) {
		loaded <- struct{}{}
		return orchdelegation.TaskStatusOutput{JobID: "job-1", Status: "running"}, nil
	}
	done := make(chan error, 1)
	go func() {
		_, err := watchTaskStatus(ctx, load, make(chan struct{}), time.Hour, func(statusEvent) {})
		done <- err
	}()
	select {
	case <-loaded:
	case <-time.After(time.Second):
		t.Fatal("status watch did not load the initial state")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("watch error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("status watch did not stop after cancellation")
	}
}

func TestStatusWatchFallsBackToPollingWhenWatcherCreationFails(t *testing.T) {
	newWatcher := newStatusWatchFSWatcher
	newStatusWatchFSWatcher = func() (*fsnotify.Watcher, error) {
		return nil, errors.New("injected watcher creation failure")
	}
	t.Cleanup(func() { newStatusWatchFSWatcher = newWatcher })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wake, closeWatcher := statusWatchWakeups(ctx, t.TempDir(), t.TempDir())
	defer closeWatcher()
	assertStatusWatchPollsToCompletion(t, ctx, wake)
}

func TestStatusWatchFallsBackToPollingWhenWatcherRegistrationFails(t *testing.T) {
	dbDir := filepath.Join(t.TempDir(), "missing")
	t.Setenv("PANDORX_DB", filepath.Join(dbDir, "pandorx.db"))
	if _, err := os.Stat(dbDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("database directory %q unexpectedly exists: %v", dbDir, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wake, closeWatcher := statusWatchWakeups(ctx, t.TempDir(), t.TempDir())
	defer closeWatcher()
	assertStatusWatchPollsToCompletion(t, ctx, wake)
}

func assertStatusWatchPollsToCompletion(t *testing.T, ctx context.Context, wake <-chan struct{}) {
	t.Helper()
	calls := 0
	load := func(context.Context) (orchdelegation.TaskStatusOutput, error) {
		calls++
		if calls == 1 {
			return orchdelegation.TaskStatusOutput{JobID: "job-1", Status: "running"}, nil
		}
		return orchdelegation.TaskStatusOutput{JobID: "job-1", Status: "done"}, nil
	}
	final, err := watchTaskStatus(ctx, load, wake, time.Millisecond, func(statusEvent) {})
	if err != nil {
		t.Fatalf("watch status: %v", err)
	}
	if final.Status != "done" || calls != 2 {
		t.Fatalf("final status = %q after %d loads; want done after polling", final.Status, calls)
	}
}

func TestWatchTaskStatusHonoursCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	load := func(context.Context) (orchdelegation.TaskStatusOutput, error) {
		return orchdelegation.TaskStatusOutput{JobID: "job-1", Status: "running"}, nil
	}
	if _, err := watchTaskStatus(ctx, load, make(chan struct{}), time.Hour, func(statusEvent) {}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestFollowJobCheckpointsReplaysPagesAcrossHumanDecisions(t *testing.T) {
	const after = int64(4)
	page := make([]project.DelegateJobEvent, jobEventPageSize)
	for i := range page {
		page[i] = project.DelegateJobEvent{Cursor: after + int64(i) + 1, JobID: "job-1", State: "running", CauseCode: "claimed"}
	}
	page[len(page)-1] = project.DelegateJobEvent{Cursor: after + jobEventPageSize, JobID: "job-1", FromState: "running", State: "needs_input", Actor: "worker", CauseCode: "needs_input"}
	resumed := []project.DelegateJobEvent{
		{Cursor: after + jobEventPageSize + 1, JobID: "job-1", FromState: "needs_input", State: "queued", Actor: "human", CauseCode: "human_answer"},
		{Cursor: after + jobEventPageSize + 2, JobID: "job-1", FromState: "queued", State: "awaiting_review_approval", Actor: "worker", CauseCode: "awaiting_review"},
		{Cursor: after + jobEventPageSize + 3, JobID: "job-1", FromState: "awaiting_review_approval", State: "running", Actor: "human", CauseCode: "review_approved"},
		{Cursor: after + jobEventPageSize + 4, JobID: "job-1", FromState: "running", State: "done", Actor: "worker", CauseCode: "completed"},
	}
	statuses := []orchdelegation.TaskStatusOutput{
		{JobID: "job-1", Status: "needs_input", Question: "Choose a target", UserAnswer: "secret answer", Title: "secret prompt", RecentOutput: "secret log"},
		{JobID: "job-1", Status: "done", UserAnswer: "secret answer", Title: "secret prompt", RecentOutput: "secret log"},
	}
	var afterCursors []int64
	statusIndex := 0
	load := func(context.Context) (orchdelegation.TaskStatusOutput, error) {
		status := statuses[statusIndex]
		statusIndex++
		return status, nil
	}
	list := func(_ context.Context, jobID string, cursor int64, limit int) ([]project.DelegateJobEvent, error) {
		if jobID != "job-1" || limit != jobEventPageSize {
			t.Fatalf("ListJobEvents(job=%q, limit=%d)", jobID, limit)
		}
		afterCursors = append(afterCursors, cursor)
		if len(afterCursors) == 1 {
			return page, nil
		}
		return resumed, nil
	}
	var emitted []statusCheckpointEvent
	final, err := followJobCheckpoints(context.Background(), "job-1", after, load, list, make(chan struct{}), time.Hour,
		func(event statusCheckpointEvent) error { emitted = append(emitted, event); return nil })
	if err != nil || final.Status != "done" || len(emitted) != jobEventPageSize+len(resumed) {
		t.Fatalf("final=%+v events=%d error=%v", final, len(emitted), err)
	}
	if len(afterCursors) != 2 || afterCursors[0] != after || afterCursors[1] != page[len(page)-1].Cursor {
		t.Fatalf("exclusive page cursors = %v", afterCursors)
	}
	checkpoint := emitted[len(page)-1]
	if checkpoint.Question != "Choose a target" || emitted[len(page)+2].CauseCode != "review_approved" {
		t.Fatalf("checkpoint/resume events = %+v %+v", checkpoint, emitted[len(page):])
	}
	encoded, _ := json.Marshal(emitted)
	if !strings.Contains(string(encoded), `"cursor":1004`) || !strings.Contains(string(encoded), `"cause_code":"review_approved"`) {
		t.Fatalf("NDJSON event fields missing: %s", encoded)
	}
	for _, secret := range []string{"secret answer", "secret prompt", "secret log"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("checkpoint output leaked %q", secret)
		}
	}
}

func TestFollowJobCheckpointsPreservesTerminalFailuresAndOutputErrors(t *testing.T) {
	for _, state := range []string{"failed", "expired", "skipped"} {
		load := func(context.Context) (orchdelegation.TaskStatusOutput, error) {
			return orchdelegation.TaskStatusOutput{JobID: "job-1", Status: state, ResultCode: "provider_auth_failed"}, nil
		}
		list := func(context.Context, string, int64, int) ([]project.DelegateJobEvent, error) {
			return []project.DelegateJobEvent{{Cursor: 1, JobID: "job-1", State: state, CauseCode: "worker_failed"}}, nil
		}
		_, err := followJobCheckpoints(context.Background(), "job-1", 0, load, list, make(chan struct{}), time.Hour,
			func(statusCheckpointEvent) error { return nil })
		if err == nil || !strings.Contains(err.Error(), state) || !strings.Contains(err.Error(), "provider_auth_failed") {
			t.Fatalf("%s: error = %v", state, err)
		}
	}
	for _, tc := range []struct{ resultCode, want string }{
		{"", "job-1 ended cancelled"},
		{"user_cancelled", "job-1 ended cancelled (user_cancelled)"},
	} {
		cancelled := orchdelegation.TaskStatusOutput{JobID: "job-1", Status: "cancelled", ResultCode: tc.resultCode, Summary: "normal truncated job output"}
		cancelList := func(context.Context, string, int64, int) ([]project.DelegateJobEvent, error) {
			return []project.DelegateJobEvent{{Cursor: 1, JobID: "job-1", State: "cancelling"}, {Cursor: 2, JobID: "job-1", State: "cancelled"}}, nil
		}
		emitted := 0
		final, err := followJobCheckpoints(context.Background(), "job-1", 0,
			func(context.Context) (orchdelegation.TaskStatusOutput, error) { return cancelled, nil }, cancelList, make(chan struct{}), time.Hour, func(statusCheckpointEvent) error { emitted++; return nil })
		if final.Status != "cancelled" || emitted != 2 || err == nil || err.Error() != tc.want {
			t.Fatalf("final=%+v error=%v", final, err)
		}
	}
	load := func(context.Context) (orchdelegation.TaskStatusOutput, error) {
		return orchdelegation.TaskStatusOutput{JobID: "job-1", Status: "running"}, nil
	}
	listCalls := 0
	list := func(context.Context, string, int64, int) ([]project.DelegateJobEvent, error) {
		listCalls++
		return []project.DelegateJobEvent{{Cursor: 1, JobID: "job-1", State: "running", CauseCode: "claimed"}}, nil
	}
	_, err := followJobCheckpoints(context.Background(), "job-1", 0, load, list, make(chan struct{}), time.Hour,
		func(statusCheckpointEvent) error { return io.ErrClosedPipe })
	if !errors.Is(err, io.ErrClosedPipe) || listCalls != 1 {
		t.Fatalf("error=%v list calls=%d, want closed pipe and one read", err, listCalls)
	}
}

func TestFollowJobCheckpointsHonoursCancellationAndTimeout(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	load := func(context.Context) (orchdelegation.TaskStatusOutput, error) {
		return orchdelegation.TaskStatusOutput{JobID: "job-1", Status: "running"}, nil
	}
	list := func(context.Context, string, int64, int) ([]project.DelegateJobEvent, error) {
		cancel()
		return nil, nil
	}
	if _, err := followJobCheckpoints(ctx, "job-1", 0, load, list, make(chan struct{}), time.Hour, func(statusCheckpointEvent) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel error = %v", err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	idleList := func(context.Context, string, int64, int) ([]project.DelegateJobEvent, error) { return nil, nil }
	if _, err := followJobCheckpoints(ctx, "job-1", 0, load, idleList, make(chan struct{}), time.Hour, func(statusCheckpointEvent) error { return nil }); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout error = %v", err)
	}
}

func TestFollowJobCheckpointsSlowClientDoesNotBlockProducerAndCanResume(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "jobs.db")
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	job := &project.DelegateJob{ID: "slow-client-job", Role: "implementer", Task: "synthetic", State: "queued"}
	if err := repo.Enqueue(ctx, job); err != nil {
		t.Fatal(err)
	}
	claimed, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	lease := delegate_jobs.Lease{JobID: claimed.ID, WorkerID: claimed.ClaimedBy, Generation: claimed.LeaseGeneration, AttemptID: claimed.AttemptID}
	writerDB, err := platsqlite.OpenReadWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer writerDB.Close()
	writerRepo := projectsqlite.NewDelegateJobRepositorySQLite(writerDB.DB)
	t.Setenv("PANDORX_DB", dbPath)

	load := func(ctx context.Context) (orchdelegation.TaskStatusOutput, error) {
		current, err := repo.Get(ctx, job.ID)
		if err != nil {
			return orchdelegation.TaskStatusOutput{}, err
		}
		return orchdelegation.TaskStatusOutput{JobID: job.ID, Status: current.State}, nil
	}
	list := func(ctx context.Context, jobID string, after int64, limit int) ([]project.DelegateJobEvent, error) {
		if limit != jobEventPageSize {
			t.Errorf("event page limit = %d, want bounded page size %d", limit, jobEventPageSize)
		}
		return listDurableJobEvents(ctx, filepath.Dir(dbPath), jobID, after, limit)
	}

	followCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	wake := make(chan struct{}, 1)
	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	releaseClient := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseClient()
	var emitted []statusCheckpointEvent
	type result struct {
		status orchdelegation.TaskStatusOutput
		err    error
	}
	finished := make(chan result, 1)
	go func() {
		status, err := followJobCheckpoints(followCtx, job.ID, 0, load, list, wake, time.Hour,
			func(event statusCheckpointEvent) error {
				emitted = append(emitted, event)
				if len(emitted) == 1 {
					close(entered)
					<-release
				}
				return nil
			})
		finished <- result{status: status, err: err}
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("slow client did not receive the initial event")
	}

	writerDone := make(chan error, 1)
	go func() {
		writerDone <- writerRepo.Complete(ctx, lease, "lineage", "step", "synthetic output", time.Now().UTC())
	}()
	select {
	case err := <-writerDone:
		if err != nil {
			cancel()
			releaseClient()
			t.Fatalf("producer could not commit while client output was blocked: %v", err)
		}
	case <-time.After(time.Second):
		cancel()
		releaseClient()
		t.Fatal("producer commit blocked behind the slow status client")
	}

	for range 32 {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	if cap(wake) != 1 || len(wake) != 1 {
		cancel()
		releaseClient()
		t.Fatalf("wake channel capacity/occupancy = %d/%d, want bounded coalescing capacity 1", cap(wake), len(wake))
	}
	cancel()
	releaseClient()
	var first result
	select {
	case first = <-finished:
	case <-time.After(time.Second):
		t.Fatal("status watcher did not stop after cancellation")
	}
	if !errors.Is(first.err, context.Canceled) {
		t.Fatalf("status watcher error = %v, want context.Canceled", first.err)
	}
	if len(emitted) != 1 {
		t.Fatalf("events after cancellation = %+v, want only the successfully emitted first event", emitted)
	}
	lastCursor := emitted[0].Cursor

	var resumed []statusCheckpointEvent
	final, err := followJobCheckpoints(ctx, job.ID, lastCursor, load, list, make(chan struct{}, 1), time.Hour,
		func(event statusCheckpointEvent) error {
			resumed = append(resumed, event)
			return nil
		})
	if err != nil || final.Status != "done" {
		t.Fatalf("resumed status = %+v, error = %v; want done", final, err)
	}
	if len(resumed) != 2 || resumed[0].Cursor <= lastCursor || resumed[1].Cursor <= resumed[0].Cursor || resumed[1].State != "done" {
		t.Fatalf("resumed events = %+v, want ordered running and done events after cursor %d", resumed, lastCursor)
	}
}
