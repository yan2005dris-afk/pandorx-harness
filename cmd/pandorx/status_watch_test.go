package main

import (
	"context"
	"errors"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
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
