package status_test

import (
	"context"
	"errors"
	"testing"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/artifacts"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/status"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/worklog"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

type workItemsStub struct {
	items []artifacts.WorkItemRef
	board []worklog.BoardTicket
	err   error
}

func (s workItemsStub) ListWorkItems(context.Context) ([]artifacts.WorkItemRef, error) {
	return s.items, s.err
}
func (s workItemsStub) RecentBoard(context.Context, int) ([]worklog.BoardTicket, error) {
	return s.board, s.err
}

func TestStatusAnnotatesRecentBoardStateAndRole(t *testing.T) {
	items := []artifacts.WorkItemRef{{Slug: "task-1", Title: "Task 1", Stage: "plan", Active: true}}
	board := []worklog.BoardTicket{{Entry: project.WorkLogEntry{ID: "wl_0123456789abcdef", Title: "Task 1", Status: project.WorkStatusOpen, Role: "implementer"}, Ready: true}}
	svc := status.NewService(workItemsStub{items: items, board: board}, nil, rolesStub{}, workspaceStub{workspace: status.Workspace{Initialized: true}}, nil)
	got, err := svc.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.WorkItems) != 1 || got.WorkItems[0].BoardStatus != "ready" || got.WorkItems[0].Role != "implementer" {
		t.Fatalf("recent board was not included: %+v", got.WorkItems)
	}
}

type jobsStub struct {
	jobs []project.DelegateJob
	err  error
}

func (s jobsStub) List(context.Context, ...string) ([]project.DelegateJob, error) {
	return s.jobs, s.err
}

type rolesStub struct {
	roles governance.RoleAssignments
	err   error
}

func (s rolesStub) RoleAssignments(context.Context) (governance.RoleAssignments, error) {
	return s.roles, s.err
}

type workspaceStub struct {
	workspace status.Workspace
	err       error
}

func (s workspaceStub) Workspace(context.Context) (status.Workspace, error) {
	return s.workspace, s.err
}

type activityStub string

func (s activityStub) LastActivity(context.Context, project.DelegateJob) (string, error) {
	return string(s), nil
}

func TestStatusReportsStableEmptyStateForUninitializedWorkspace(t *testing.T) {
	svc := status.NewService(workItemsStub{}, nil, rolesStub{}, workspaceStub{}, nil)
	got, err := svc.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Schema != status.Schema || got.WorkItems == nil || got.Jobs == nil {
		t.Fatalf("unstable empty result: %+v", got)
	}
	if got.Workspace.Initialized {
		t.Fatal("uninitialized workspace changed")
	}
}

func TestStatusReportsJobsAndRunningActivity(t *testing.T) {
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	jobs := []project.DelegateJob{
		{ID: "run", State: "running", Role: "implementer", Model: "gpt-test", CreatedAt: now.Add(-time.Minute)},
		{ID: "bad", State: "failed", Role: "reviewer", Error: "provider failed", CreatedAt: now.Add(-time.Hour)},
	}
	svc := status.NewService(workItemsStub{}, jobsStub{jobs: jobs}, rolesStub{roles: governance.RoleAssignments{AllowModelOverride: true}}, workspaceStub{workspace: status.Workspace{Initialized: true}}, activityStub("writing file")).WithClock(func() time.Time { return now })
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
	svc := status.NewService(workItemsStub{err: errors.New("read failed")}, nil, rolesStub{}, workspaceStub{}, nil)
	if _, err := svc.Status(context.Background()); err == nil {
		t.Fatal("expected work item error")
	}
}
