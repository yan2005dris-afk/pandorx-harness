package ipc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/pdd"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

// handleStudioBoardMutation serves tasks/create and tasks/move: the broker owns
// the workspace database, applies the write and answers the A46 projection of
// the task. Studio never opens the database.
func (s *jobStdioSession) handleStudioBoardMutation(ctx context.Context, method string, params jobProtocolParams) (any, *jobRPCError) {
	kind := map[string]string{"tasks/create": "tasks_create", "tasks/move": "tasks_move"}[method]
	if params.Type != kind {
		return nil, rpcError(-32602, "invalid params", "invalid_params")
	}
	slug := strings.TrimSpace(params.TaskSlug)
	status := pdd.TaskStatus(strings.TrimSpace(params.Status))
	if slug == "" || params.ExpectedRevision < 0 {
		return nil, rpcError(-32602, "invalid params", "invalid_params")
	}
	if method == "tasks/create" {
		if strings.TrimSpace(params.Title) == "" {
			return nil, rpcError(-32602, "invalid params", "invalid_params")
		}
		if status == "" {
			status = pdd.TaskStatusPlan
		}
	} else if status == "" {
		return nil, rpcError(-32602, "invalid params", "invalid_params")
	}
	if !status.Valid() {
		return nil, rpcError(-32602, "invalid params", "invalid_params")
	}

	db, err := sqlite.Open(s.dbPath, sqlite.ScopeWorkspace)
	if err != nil {
		_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: open board database failed: %v\n", err)
		return nil, rpcError(-32000, "tasks unavailable", "internal_error")
	}
	defer db.Close()

	task, err := mutateBoardTask(ctx, pdd.NewBoardStoreSQLite(db), method, slug, strings.TrimSpace(params.Title), status, params.ExpectedRevision)
	if err != nil {
		return nil, boardMutationError(s.diagnostics, params, slug, err)
	}
	return studioTaskDetail(task), nil
}

// mutateBoardTask applies one board write. tasks/move reads the task first and
// changes only its status; without an explicit revision it still writes with
// the revision it read, so a concurrent change is a conflict instead of a lost
// update.
func mutateBoardTask(ctx context.Context, store *pdd.BoardStoreSQLite, method, slug, title string, status pdd.TaskStatus, expectedRevision int64) (pdd.Task, error) {
	if method == "tasks/create" {
		// An absent revision is sent as 0: a new task inserts, and an existing
		// one answers the typed revision conflict instead of an internal error.
		expected := expectedRevision
		return store.UpsertTask(ctx, pdd.Task{Slug: slug, Title: title, Status: status, ExpectedRevision: &expected})
	}
	task, err := store.GetTaskBySlug(ctx, slug)
	if err != nil {
		return pdd.Task{}, err
	}
	expected := task.Revision
	if expectedRevision > 0 {
		expected = expectedRevision
	}
	task.Status = status
	task.ExpectedRevision = &expected
	return store.UpsertTask(ctx, task)
}

// boardMutationError maps a board failure onto the protocol codes: a missing
// task and a moved revision are typed, everything else stays internal without
// leaking the SQLite details.
func boardMutationError(diagnostics io.Writer, params jobProtocolParams, slug string, err error) *jobRPCError {
	var conflict *pdd.RevisionConflictError
	switch {
	case errors.Is(err, pdd.ErrTaskNotFound):
		return rpcError(-32004, "task not found", "task_not_found")
	case errors.As(err, &conflict):
		return &jobRPCError{Code: -32005, Message: "the task revision moved", Data: map[string]any{
			"protocol": params.Protocol, "version": 1, "type": "error", "request_id": params.RequestID,
			"error": map[string]any{"code": "stale_version", "details": map[string]any{"expected": conflict.Expected, "current": conflict.Actual}},
		}}
	default:
		_, _ = fmt.Fprintf(diagnostics, "pandorx job stdio: write task %s failed: %v\n", slug, err)
		return rpcError(-32000, "tasks unavailable", "internal_error")
	}
}
