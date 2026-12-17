package main

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"

	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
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
	CancelReason   string     `json:"cancel_reason,omitempty"`
}

func eventOf(s orchdelegation.TaskStatusOutput) statusEvent {
	id := s.JobID
	if id == "" {
		id = s.LineageID
	}
	ev := statusEvent{ID: id, State: s.Status, Phase: s.ProgressPhase, Activity: s.LastActivity,
		ActivityAt: s.LastActivityAt, Review: s.Review, CancelReason: s.CancelReason}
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

const jobEventPageSize = 1000

type statusCheckpointEvent struct {
	Time      time.Time `json:"time"`
	JobID     string    `json:"job_id"`
	Cursor    int64     `json:"cursor"`
	FromState string    `json:"from_state,omitempty"`
	State     string    `json:"state"`
	Actor     string    `json:"actor,omitempty"`
	CauseCode string    `json:"cause_code"`
	Question  string    `json:"question,omitempty"`
}

func followJobCheckpoints(ctx context.Context, jobID string, afterCursor int64,
	load func(context.Context) (orchdelegation.TaskStatusOutput, error),
	list func(context.Context, string, int64, int) ([]project.DelegateJobEvent, error),
	wake <-chan struct{}, tick time.Duration, emit func(statusCheckpointEvent) error) (orchdelegation.TaskStatusOutput, error) {
	if jobID == "" {
		return orchdelegation.TaskStatusOutput{}, fmt.Errorf("job checkpoint watch: job id is required")
	}
	if afterCursor < 0 {
		return orchdelegation.TaskStatusOutput{}, fmt.Errorf("job checkpoint watch: event cursor must not be negative")
	}
	cursor := afterCursor
	for {
		if err := ctx.Err(); err != nil {
			return orchdelegation.TaskStatusOutput{}, err
		}
		status, err := load(ctx)
		if err != nil {
			return status, err
		}
		events, err := list(ctx, jobID, cursor, jobEventPageSize)
		if err != nil {
			return status, err
		}
		for _, event := range events {
			if err := ctx.Err(); err != nil {
				return status, err
			}
			if event.JobID != jobID {
				return status, fmt.Errorf("job checkpoint watch: event cursor %d belongs to job %q, not %q", event.Cursor, event.JobID, jobID)
			}
			if event.Cursor <= cursor {
				return status, fmt.Errorf("job checkpoint watch: event cursor %d is not greater than %d", event.Cursor, cursor)
			}
			out := statusCheckpointEvent{
				Time: event.CreatedAt, JobID: event.JobID, Cursor: event.Cursor,
				FromState: event.FromState, State: event.State, Actor: event.Actor, CauseCode: event.CauseCode,
			}
			if event.State == "needs_input" && status.Status == "needs_input" {
				out.Question = status.Question
			}
			if err := emit(out); err != nil {
				return status, err
			}
			cursor = event.Cursor
			if terminalJobState(event.State) {
				return status, terminalJobStateError(jobID, event.State, status.ResultCode)
			}
		}
		if terminalJobState(status.Status) {
			return status, terminalJobStateError(jobID, status.Status, status.ResultCode)
		}
		if len(events) >= jobEventPageSize {
			continue
		}
		select {
		case <-ctx.Done():
			return status, ctx.Err()
		case _, ok := <-wake:
			if !ok {
				wake = nil
			}
		case <-time.After(tick):
		}
	}
}

func terminalJobState(state string) bool {
	return state == "done" || state == "completed" || state == "failed" ||
		state == "expired" || state == "skipped" || state == "cancelled"
}

func terminalJobStateError(jobID, state, resultCode string) error {
	if state != "failed" && state != "expired" && state != "skipped" && state != "cancelled" {
		return nil
	}
	if resultCode != "" {
		return fmt.Errorf("%s ended %s (%s)", jobID, state, resultCode)
	}
	return fmt.Errorf("%s ended %s", jobID, state)
}
