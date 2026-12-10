package main

import (
	"context"
	"errors"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"strings"
	"testing"
	"time"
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
