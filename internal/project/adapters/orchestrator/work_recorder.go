package orchestrator

import (
	"context"
	"fmt"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/worklog"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// WorkRecorder records the work of a project.
//
// It is the project context's implementation of the orchestrator's work log
// recorder port.
type WorkRecorder struct {
	service *worklog.Service
}

// NewWorkRecorder wires the recorder to the work log it appends to.
//
// The constructor takes the port, not the adapter that satisfies it: what
// this type needs is the ability to append an entry, and whoever wires it
// decides where the memory lives.
func NewWorkRecorder(repository worklog.Repository) *WorkRecorder {
	return &WorkRecorder{service: worklog.NewService(repository)}
}

// RecordWork appends a unit of work to the work log of the project.
func (r *WorkRecorder) RecordWork(ctx context.Context, kind, title, body, status string, files []string) error {
	if r == nil || r.service == nil {
		return fmt.Errorf("work recorder: service is required")
	}
	entry := &project.WorkLogEntry{
		ID:     project.NewWorkLogEntryID(),
		Kind:   project.WorkKind(kind),
		Title:  title,
		Body:   body,
		Status: project.WorkStatus(status),
		Files:  files,
	}
	if _, err := r.service.Record(ctx, entry); err != nil {
		return err
	}
	return nil
}
