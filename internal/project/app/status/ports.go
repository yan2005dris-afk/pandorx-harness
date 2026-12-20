package status

import (
	"context"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/worklog"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// WorkItemRef is the lightweight summary of a work item the status reports.
// It is declared here, on the consumer side of the port, so the application
// does not depend on the adapter that lists the items.
type WorkItemRef struct {
	Slug   string `json:"slug"`
	Title  string `json:"title,omitempty"`
	Stage  string `json:"stage"`
	Active bool   `json:"active"`
}

// Reader ports expose only the facts needed to report a project status.
type WorkItemReader interface {
	ListWorkItems(context.Context) ([]WorkItemRef, error)
	RecentBoard(context.Context, int) ([]worklog.BoardTicket, error)
}

type JobReader interface {
	List(context.Context, ...string) ([]project.DelegateJob, error)
}

type RoleReader interface {
	RoleAssignments(context.Context) (governance.RoleAssignments, error)
}

type WorkspaceReader interface {
	Workspace(context.Context) (Workspace, error)
}

type ActivityReader interface {
	LastActivity(context.Context, project.DelegateJob) (string, error)
}

// Workspace contains only non-secret workspace facts.
type Workspace struct {
	Path              string
	Initialized       bool
	DatabasePath      string
	DelegationAllowed bool
	DelegationScope   string
	DelegationReason  string
	DelegationSource  string
}

// Job is a presentation-safe snapshot of a delegation job.
type Job struct {
	ID, State, Role, Provider, Model, Task string
	CreatedAt                              time.Time
	Age                                    string
	LastActivity                           string
}

type WorkItem struct {
	Slug        string `json:"slug"`
	Title       string `json:"title,omitempty"`
	Stage       string `json:"stage"`
	Active      bool   `json:"active"`
	BoardStatus string `json:"board_status,omitempty"`
	Role        string `json:"role,omitempty"`
}

// Report is the stable status payload. JSON field tags are part of the CLI contract.
type Report struct {
	Schema    string                     `json:"schema"`
	WorkItems []WorkItem                 `json:"work_items"`
	Jobs      []Job                      `json:"jobs"`
	Roles     governance.RoleAssignments `json:"roles"`
	Workspace Workspace                  `json:"workspace"`
}
