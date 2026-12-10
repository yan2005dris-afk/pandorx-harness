package worklog

import (
	"context"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// Repository is the store of the work log.
type Repository interface {
	// AppendWorkEntry appends an entry and returns it with the sequence
	// the log assigned it.
	AppendWorkEntry(ctx context.Context, entry *project.WorkLogEntry) (*project.WorkLogEntry, error)

	// LatestWorkEntries returns the most recent entries, newest first.
	LatestWorkEntries(ctx context.Context, kind project.WorkKind, limit int) ([]project.WorkLogEntry, error)

	// LatestOpenEntry returns the most recent entry that is still open.
	LatestOpenEntry(ctx context.Context, kind project.WorkKind) (*project.WorkLogEntry, error)

	// PutState stores the project state.
	PutState(ctx context.Context, state *project.ProjectState) error

	// GetState returns the project state, or nil when there is none.
	GetState(ctx context.Context) (*project.ProjectState, error)
}
