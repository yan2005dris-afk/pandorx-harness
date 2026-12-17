package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/fsnotify/fsnotify"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

const groupEventBatchSize = 1000

var newGroupWaitFSWatcher = fsnotify.NewWatcher

type groupWaitMetrics struct {
	DatabaseQueries                    int  `json:"database_queries"`
	WaitNotifications                  int  `json:"wait_notifications"`
	CoordinatorProviderCalls           int  `json:"coordinator_provider_calls"`
	CoordinatorTokensIn                int  `json:"coordinator_tokens_in"`
	CoordinatorTokensOut               int  `json:"coordinator_tokens_out"`
	ImplementationReviewUsageAvailable bool `json:"implementation_review_usage_available"`
}

type groupWaitOutput struct {
	GroupID  string                          `json:"group_id"`
	Cursor   int64                           `json:"cursor"`
	Complete bool                            `json:"complete"`
	TimedOut bool                            `json:"timed_out"`
	Events   []project.DelegateJobGroupEvent `json:"events"`
	Jobs     []project.DelegateJob           `json:"jobs"`
	Metrics  groupWaitMetrics                `json:"metrics"`
}

func waitForGroup(ctx context.Context, dbPath string, groups delegate_jobs.GroupRepository, groupID string, cursor int64) (groupWaitOutput, error) {
	if cursor < 0 {
		return groupWaitOutput{}, fmt.Errorf("job wait: group cursor must not be negative")
	}
	dbPath, err := filepath.Abs(dbPath)
	if err != nil {
		return groupWaitOutput{}, fmt.Errorf("job wait: resolve database path: %w", err)
	}
	watcher, err := newGroupWaitFSWatcher()
	if err != nil {
		return groupWaitOutput{}, fmt.Errorf("job wait: create database watcher: %w", err)
	}
	defer func() { _ = watcher.Close() }()
	if err := watcher.Add(filepath.Dir(dbPath)); err != nil {
		return groupWaitOutput{}, fmt.Errorf("job wait: watch database directory: %w", err)
	}
	group, err := groups.Group(ctx, groupID)
	if err != nil {
		if errors.Is(err, delegate_jobs.ErrGroupNotFound) {
			return groupWaitOutput{}, fmt.Errorf("job wait: group %q not found", groupID)
		}
		return groupWaitOutput{}, fmt.Errorf("job wait: read group %q: %w", groupID, err)
	}

	out := groupWaitOutput{GroupID: group.ID, Cursor: cursor, Events: []project.DelegateJobGroupEvent{}}
	out.Metrics.DatabaseQueries = 1 // initial group existence and policy read
	for {
		events, err := groups.ListGroupEvents(ctx, groupID, out.Cursor, groupEventBatchSize)
		out.Metrics.DatabaseQueries += 2 // event read and its group-existence check
		if err != nil {
			return groupWaitOutput{}, fmt.Errorf("job wait: read group events: %w", err)
		}
		out.Events = append(out.Events, events...)
		if len(events) > 0 {
			out.Cursor = events[len(events)-1].Cursor
		}

		jobs, err := groups.ListGroup(ctx, groupID)
		out.Metrics.DatabaseQueries += 2 // job list and its group-existence check
		if err != nil {
			return groupWaitOutput{}, fmt.Errorf("job wait: read group jobs: %w", err)
		}
		out.Jobs = jobs
		if groupEventsNeedAttention(events) {
			return out, nil
		}
		if groupJobsComplete(jobs) {
			out.Complete = true
			return out, nil
		}
		if len(events) == groupEventBatchSize {
			continue
		}

		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case event, ok := <-watcher.Events:
			if !ok {
				return groupWaitOutput{}, errors.New("job wait: database watcher closed")
			}
			if !groupDatabaseChanged(event.Name, dbPath) {
				continue
			}
			out.Metrics.WaitNotifications++
		case watchErr, ok := <-watcher.Errors:
			if !ok {
				return groupWaitOutput{}, errors.New("job wait: database watcher closed")
			}
			if watchErr != nil {
				return groupWaitOutput{}, fmt.Errorf("job wait: database watcher: %w", watchErr)
			}
		}
	}
}

func groupDatabaseChanged(changedPath, dbPath string) bool {
	changedPath, err := filepath.Abs(changedPath)
	if err != nil {
		return false
	}
	return changedPath == dbPath || changedPath == dbPath+"-wal" || changedPath == dbPath+"-shm"
}

func groupEventsNeedAttention(events []project.DelegateJobGroupEvent) bool {
	for _, event := range events {
		if event.Kind == project.GroupEventPRPublished {
			return true
		}
		switch event.State {
		case string(project.DelegateJobNeedsInput), string(project.DelegateJobAwaitingReviewApproval),
			string(project.DelegateJobFailed), string(project.DelegateJobExpired), string(project.DelegateJobSkipped):
			return true
		}
	}
	return false
}

func groupJobsComplete(jobs []project.DelegateJob) bool {
	if len(jobs) == 0 {
		return false
	}
	for _, job := range jobs {
		switch job.State {
		case string(project.DelegateJobDone), string(project.DelegateJobFailed), string(project.DelegateJobExpired), string(project.DelegateJobSkipped), string(project.DelegateJobCancelled):
		default:
			return false
		}
	}
	return true
}
