package main

import (
	"context"
	"errors"
	"fmt"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"reflect"
	"time"
)

// errWorkerLost ends a watch whose running job stopped renewing its lease.
var errWorkerLost = errors.New("the worker lost its heartbeat (lease expired): it may have crashed")

// statusEvent is one change seen by `pandorx status --watch`; with --json it
// is written as one NDJSON line.
type statusEvent struct {
	Time           time.Time  `json:"time"`
	ID             string     `json:"id"`
	State          string     `json:"state"`
	Phase          string     `json:"phase,omitempty"`
	Activity       string     `json:"activity,omitempty"`
	ActivityAt     *time.Time `json:"activity_at,omitempty"`
	HeartbeatAlive *bool      `json:"heartbeat_alive,omitempty"`
	Review         string     `json:"review,omitempty"`
}

func eventOf(s orchdelegation.TaskStatusOutput) statusEvent {
	id := s.JobID
	if id == "" {
		id = s.LineageID
	}
	ev := statusEvent{ID: id, State: s.Status, Phase: s.ProgressPhase, Activity: s.LastActivity,
		ActivityAt: s.LastActivityAt, Review: s.Review}
	if s.Heartbeat != nil {
		alive := s.Heartbeat.Alive
		ev.HeartbeatAlive = &alive
	}
	return ev
}

// watchTaskStatus reloads the status each time wake fires (a write to the job
// log or the database) and at least every tick (a lost lease writes nothing),
// emits only what changed, and returns at a terminal state. Human checkpoints
// (needs_input, awaiting_review_approval) and success end without error.
func watchTaskStatus(ctx context.Context, load func(context.Context) (orchdelegation.TaskStatusOutput, error),
	wake <-chan struct{}, tick time.Duration, emit func(statusEvent)) (orchdelegation.TaskStatusOutput, error) {
	var last *statusEvent
	for {
		if err := ctx.Err(); err != nil {
			return orchdelegation.TaskStatusOutput{}, err
		}
		s, err := load(ctx)
		if err != nil {
			return s, err
		}
		ev := eventOf(s)
		if last == nil || !reflect.DeepEqual(*last, ev) {
			last = &ev
			out := ev
			out.Time = time.Now()
			emit(out)
		}
		if s.Heartbeat != nil && !s.Heartbeat.Alive {
			return s, errWorkerLost
		}
		switch s.Status {
		case "done", "completed", "needs_input", "awaiting_review_approval":
			return s, nil
		case "failed", "expired", "skipped":
			return s, fmt.Errorf("%s ended %s", ev.ID, s.Status)
		}
		select {
		case <-ctx.Done():
			return s, ctx.Err()
		case <-wake:
		case <-time.After(tick):
		}
	}
}
