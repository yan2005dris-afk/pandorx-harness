package status

import (
	"context"
	"fmt"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"time"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

const Schema = "pandorx.project-status/v1"

type Service struct {
	workItems WorkItemReader
	jobs      JobReader
	roles     RoleReader
	workspace WorkspaceReader
	activity  ActivityReader
	now       func() time.Time
}

func NewService(workItems WorkItemReader, jobs JobReader, roles RoleReader, workspace WorkspaceReader, activity ActivityReader) *Service {
	return &Service{workItems: workItems, jobs: jobs, roles: roles, workspace: workspace, activity: activity, now: time.Now}
}

func (s *Service) WithClock(now func() time.Time) *Service {
	if now != nil {
		s.now = now
	}
	return s
}

func (s *Service) Status(ctx context.Context) (Report, error) {
	if s == nil || s.workItems == nil || s.roles == nil || s.workspace == nil {
		return Report{}, fmt.Errorf("project status: work item, role and workspace readers are required")
	}
	out := Report{Schema: Schema, WorkItems: []WorkItem{}, Jobs: []Job{}}
	items, err := s.workItems.ListWorkItems(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("project status: read work items: %w", err)
	}
	if items != nil {
		for _, item := range items {
			out.WorkItems = append(out.WorkItems, WorkItem{Slug: item.Slug, Title: item.Title, Stage: item.Stage, Active: item.Active})
		}
	}
	workspace, err := s.workspace.Workspace(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("project status: read workspace: %w", err)
	}
	out.Workspace = workspace
	if workspace.Initialized {
		board, err := s.workItems.RecentBoard(ctx, 10)
		if err != nil {
			return Report{}, fmt.Errorf("project status: read recent work board: %w", err)
		}
		for _, ticket := range board {
			state := "closed"
			if ticket.Taken {
				state = "in progress"
			} else if ticket.Ready {
				state = "ready"
			} else if ticket.Entry.Status == project.WorkStatusOpen {
				state = "waiting"
			}
			slug := orchestration.Slug(ticket.Entry.Title)
			for i := range out.WorkItems {
				if out.WorkItems[i].Slug == slug {
					out.WorkItems[i].BoardStatus = state
					out.WorkItems[i].Role = ticket.Entry.Role
				}
			}
		}
	}
	roles, err := s.roles.RoleAssignments(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("project status: read roles: %w", err)
	}
	out.Roles = roles
	if !workspace.Initialized || s.jobs == nil {
		return out, nil
	}
	jobList, err := s.jobs.List(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("project status: read jobs: %w", err)
	}
	out.Jobs = make([]Job, 0, len(jobList))
	for _, job := range jobList {
		activity := defaultActivity(job)
		if job.State == string(jobs.DelegateJobRunning) && s.activity != nil {
			if recent, err := s.activity.LastActivity(ctx, job); err == nil && recent != "" {
				activity = recent
			}
		}
		age := "unknown"
		if !job.CreatedAt.IsZero() {
			age = s.now().Sub(job.CreatedAt).Round(time.Second).String()
		}
		out.Jobs = append(out.Jobs, Job{ID: job.ID, State: job.State, Role: job.Role, Provider: job.Provider, Model: job.Model, Task: job.Task, CreatedAt: job.CreatedAt, Age: age, LastActivity: activity})
	}
	return out, nil
}

func defaultActivity(job jobs.DelegateJob) string {
	switch job.State {
	case string(jobs.DelegateJobDone):
		return "completed"
	case string(jobs.DelegateJobFailed):
		return job.Error
	case string(jobs.DelegateJobQueued):
		return "queued"
	case string(jobs.DelegateJobRunning):
		return "running"
	case string(jobs.DelegateJobExpired):
		return "expired"
	case string(jobs.DelegateJobSkipped):
		return "skipped"
	case string(jobs.DelegateJobCancelled):
		return "cancelled"
	default:
		return job.State
	}
}
