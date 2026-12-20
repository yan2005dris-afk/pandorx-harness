package memory_test

import (
	"context"
	"errors"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/config"
	"github.com/yan2005dris-afk/pandorx/internal/memory"
)

type workItemsStub struct {
	items []memory.WorkItemRef
	board []memory.BoardTicket
	err   error
}

func (s workItemsStub) ListWorkItems(context.Context) ([]memory.WorkItemRef, error) {
	return s.items, s.err
}
func (s workItemsStub) RecentBoard(context.Context, int) ([]memory.BoardTicket, error) {
	return s.board, s.err
}

func TestStatusAnnotatesRecentBoardStateAndRole(t *testing.T) {
	items := []memory.WorkItemRef{{Slug: "task-1", Title: "Task 1", Stage: "plan", Active: true}}
	board := []memory.BoardTicket{{Entry: memory.WorkLogEntry{ID: "wl_0123456789abcdef", Title: "Task 1", Status: memory.WorkStatusOpen, Role: "implementer"}, Ready: true}}
	svc := memory.NewStatusService(workItemsStub{items: items, board: board}, nil, rolesStub{}, workspaceStub{workspace: memory.Workspace{Initialized: true}}, nil)
	got, err := svc.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.WorkItems) != 1 || got.WorkItems[0].BoardStatus != "ready" || got.WorkItems[0].Role != "implementer" {
		t.Fatalf("recent board was not included: %+v", got.WorkItems)
	}
}

type jobsStub struct {
	jobs []jobs.DelegateJob
	err  error
}

func (s jobsStub) List(context.Context, ...string) ([]jobs.DelegateJob, error) {
	return s.jobs, s.err
}

type rolesStub struct {
	roles config.RoleAssignments
	err   error
}

func (s rolesStub) RoleAssignments(context.Context) (config.RoleAssignments, error) {
	return s.roles, s.err
}

type workspaceStub struct {
	workspace memory.Workspace
	err       error
}

func (s workspaceStub) Workspace(context.Context) (memory.Workspace, error) {
	return s.workspace, s.err
}

type activityStub string

func (s activityStub) LastActivity(context.Context, jobs.DelegateJob) (string, error) {
	return string(s), nil
}

func TestStatusReportsStableEmptyStateForUninitializedWorkspace(t *testing.T) {
	svc := memory.NewStatusService(workItemsStub{}, nil, rolesStub{}, workspaceStub{}, nil)
	got, err := svc.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Schema != memory.Schema || got.WorkItems == nil || got.Jobs == nil {
		t.Fatalf("unstable empty result: %+v", got)
	}
	if got.Workspace.Initialized {
		t.Fatal("uninitialized workspace changed")
	}
}

func TestStatusReportsJobsAndRunningActivity(t *testing.T) {
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	jobs := []jobs.DelegateJob{
		{ID: "run", State: "running", Role: "implementer", Model: "gpt-test", CreatedAt: now.Add(-time.Minute)},
		{ID: "bad", State: "failed", Role: "reviewer", Error: "provider failed", CreatedAt: now.Add(-time.Hour)},
	}
	svc := memory.NewStatusService(workItemsStub{}, jobsStub{jobs: jobs}, rolesStub{roles: config.RoleAssignments{AllowModelOverride: true}}, workspaceStub{workspace: memory.Workspace{Initialized: true}}, activityStub("writing file")).WithClock(func() time.Time { return now })
	got, err := svc.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Jobs) != 2 || got.Jobs[0].LastActivity != "writing file" || got.Jobs[0].Age != "1m0s" {
		t.Fatalf("unexpected running job: %+v", got.Jobs)
	}
	if got.Jobs[1].LastActivity != "provider failed" || !got.Roles.AllowModelOverride {
		t.Fatalf("failed job or role assignment missing: %+v", got)
	}
}

func TestStatusStopsWhenWorkItemReaderFails(t *testing.T) {
	svc := memory.NewStatusService(workItemsStub{err: errors.New("read failed")}, nil, rolesStub{}, workspaceStub{}, nil)
	if _, err := svc.Status(context.Background()); err == nil {
		t.Fatal("expected work item error")
	}
}
