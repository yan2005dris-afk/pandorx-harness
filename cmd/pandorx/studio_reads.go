package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	pddsqlite "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/sqlite"
	board "github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	ipc "github.com/yan2005dris-afk/pandorx/pkg/ipc"
)

// studioTaskFields projects the identity of a board task into the A46 read
// contract: no internal field (ExpectedRevision) crosses the boundary.
func studioTaskFields(task board.Task) ipc.TaskFields {
	return ipc.TaskFields{
		ID: task.ID, Slug: task.Slug, Title: task.Title, Status: string(task.Status),
		Revision: task.Revision, ChatSessionID: task.ChatSessionID, LineageID: task.LineageID,
		ReviewVerdict: task.ReviewVerdict, CreatedAt: task.CreatedAt, UpdatedAt: task.UpdatedAt,
	}
}

// studioTaskList projects the board list into the versioned envelope.
func studioTaskList(tasks []board.Task) ipc.TaskList {
	list := ipc.TaskList{Schema: ipc.TaskListSchema, Tasks: make([]ipc.TaskSummary, 0, len(tasks))}
	for _, task := range tasks {
		list.Tasks = append(list.Tasks, ipc.TaskSummary{Schema: ipc.TaskSummarySchema, TaskFields: studioTaskFields(task)})
	}
	return list
}

// studioTaskDetail projects one task with its plan and subtasks.
func studioTaskDetail(task board.Task) ipc.TaskDetail {
	detail := ipc.TaskDetail{Schema: ipc.TaskDetailSchema, TaskFields: studioTaskFields(task), PlanMarkdown: task.PlanMarkdown}
	for _, sub := range task.Subtasks {
		detail.Subtasks = append(detail.Subtasks, ipc.TaskSubtask{
			ID: sub.ID, Seq: sub.Seq, Title: sub.Title, Description: sub.Description, Role: sub.Role,
			Status: string(sub.Status), JobID: sub.JobID, StepID: sub.StepID, Evidence: sub.Evidence,
			CreatedAt: sub.CreatedAt, UpdatedAt: sub.UpdatedAt,
		})
	}
	return detail
}

// handleTaskRead serves the Studio task reads over IPC: the broker owns the
// database and Studio only receives the A46 projection.
func (s *jobStdioSession) handleTaskRead(ctx context.Context, method string, params jobProtocolParams) (any, *jobRPCError) {
	expected := map[string]string{"tasks/list": "tasks_list", "tasks/show": "tasks_show"}[method]
	if params.Type != expected {
		return nil, rpcError(-32602, "invalid params", "invalid_params")
	}
	db, err := platsqlite.OpenReadOnly(s.dbPath)
	if err != nil {
		return nil, rpcError(-32000, "tasks unavailable", "internal_error")
	}
	defer db.Close()
	store := pddsqlite.NewBoardStoreSQLite(db)
	if method == "tasks/list" {
		tasks, err := store.ListTasks(ctx, board.TaskStatus(params.Status))
		if err != nil {
			_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: list tasks failed: %v\n", err)
			return nil, rpcError(-32000, "tasks unavailable", "internal_error")
		}
		return studioTaskList(tasks), nil
	}
	if strings.TrimSpace(params.TaskSlug) == "" {
		return nil, rpcError(-32602, "invalid params", "invalid_params")
	}
	task, err := store.GetTaskBySlug(ctx, params.TaskSlug)
	if errors.Is(err, board.ErrTaskNotFound) {
		return nil, rpcError(-32004, "task not found", "task_not_found")
	}
	if err != nil {
		_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: read task %s failed: %v\n", params.TaskSlug, err)
		return nil, rpcError(-32000, "tasks unavailable", "internal_error")
	}
	return studioTaskDetail(task), nil
}
