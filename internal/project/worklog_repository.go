package project

import (
	"context"
)

// Repository is the store of the work log.
type WorkLogRepository interface {
	// AppendWorkEntry appends an entry and returns it with the sequence
	// the log assigned it.
	AppendWorkEntry(ctx context.Context, entry *WorkLogEntry) (*WorkLogEntry, error)

	// LatestWorkEntries returns the most recent entries, newest first.
	LatestWorkEntries(ctx context.Context, kind WorkKind, limit int) ([]WorkLogEntry, error)

	// LatestOpenEntry returns the most recent entry that is still open.
	LatestOpenEntry(ctx context.Context, kind WorkKind) (*WorkLogEntry, error)

	// PutState stores the project state.
	PutState(ctx context.Context, state *ProjectState) error

	// GetState returns the project state, or nil when there is none.
	GetState(ctx context.Context) (*ProjectState, error)
}
