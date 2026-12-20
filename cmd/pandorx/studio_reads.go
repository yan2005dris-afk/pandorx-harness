package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	chatsqlite "github.com/yan2005dris-afk/pandorx/internal/chat/adapters/sqlite"
	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	pddsqlite "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/sqlite"
	board "github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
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
func (s *jobStdioSession) handleStudioRead(ctx context.Context, method string, params jobProtocolParams) (any, *jobRPCError) {
	expected := map[string]string{
		"tasks/list": "tasks_list", "tasks/show": "tasks_show",
		"runs/show": "runs_show", "conversation/show": "conversation_show",
	}[method]
	if params.Type != expected {
		return nil, rpcError(-32602, "invalid params", "invalid_params")
	}
	db, err := platsqlite.OpenReadOnly(s.dbPath)
	if err != nil {
		return nil, rpcError(-32000, "tasks unavailable", "internal_error")
	}
	defer db.Close()
	if method == "runs/show" {
		if strings.TrimSpace(params.RunID) == "" {
			return nil, rpcError(-32602, "invalid params", "invalid_params")
		}
		run, err := projectsqlite.NewExecutionRunRepositorySQLite(db.DB).Get(ctx, params.RunID)
		if errors.Is(err, delegate_jobs.ErrRunNotFound) {
			return nil, rpcError(-32004, "run not found", "run_not_found")
		}
		if err != nil {
			_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: read run %s failed: %v\n", params.RunID, err)
			return nil, rpcError(-32000, "run unavailable", "internal_error")
		}
		return studioRun(run), nil
	}
	if method == "conversation/show" {
		if strings.TrimSpace(params.ConversationID) == "" {
			return nil, rpcError(-32602, "invalid params", "invalid_params")
		}
		repo := chatsqlite.NewChatRepositorySQLite(db)
		sess, err := repo.GetSession(ctx, params.ConversationID)
		if err != nil {
			_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: read conversation %s failed: %v\n", params.ConversationID, err)
			return nil, rpcError(-32000, "conversation unavailable", "internal_error")
		}
		if sess == nil {
			return nil, rpcError(-32004, "conversation not found", "conversation_not_found")
		}
		messages, err := repo.ListMessages(ctx, params.ConversationID, studioConversationMessages)
		if err != nil {
			_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: list messages of %s failed: %v\n", params.ConversationID, err)
			return nil, rpcError(-32000, "conversation unavailable", "internal_error")
		}
		return studioConversation(*sess, messages), nil
	}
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

// studioConversationMessages bounds the conversation read: Studio pages the
// newest turns and the whole thread never travels in one frame.
const studioConversationMessages = 500

// studioRun projects one ExecutionRun into the A46 contract.
func studioRun(run project.ExecutionRun) ipc.Run {
	return ipc.Run{
		Schema: ipc.RunSchema,
		ID:     run.ID,
		Task: ipc.RunTask{
			Slug: run.Task.Slug, Representation: string(run.Task.Representation),
			Revision: int(run.Task.Revision), Status: string(run.Task.Status), PlanHash: run.Task.PlanHash,
		},
		Authorization: ipc.RunAuthorization{
			Basis: string(run.Authorization.Basis), ApprovalID: run.Authorization.ApprovalID,
			Scope: string(run.Authorization.Scope), Source: string(run.Authorization.Source), Reason: run.Authorization.Reason,
		},
		References: ipc.RunReferences{LineageID: run.References.LineageID, StepID: run.References.StepID},
		State:      string(run.State), Generation: run.Generation,
		CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt,
	}
}

// studioConversation projects one conversation with its newest messages.
func studioConversation(sess chat.ChatSession, messages []chat.ChatMessage) ipc.Conversation {
	conversation := ipc.Conversation{
		Schema: ipc.ConversationSchema, ID: sess.ID, TaskID: sess.TaskID, LineageID: sess.LineageID,
		UpdatedAt: sess.UpdatedAt, MessageCount: sess.MessageCount, Messages: make([]ipc.Message, 0, len(messages)),
	}
	for _, message := range messages {
		projected := ipc.Message{
			Schema: ipc.MessageSchema, ID: message.ID, ConversationID: message.SessionID, Role: string(message.Role),
			Content: message.Content, Formal: message.Formal, TaskID: message.TaskID, LineageID: message.LineageID,
			Provider: message.Provider, Model: message.Model, TokensIn: message.TokensIn, TokensOut: message.TokensOut,
			CostUSD: message.CostUSD, DurationMS: message.DurationMs, CreatedAt: message.CreatedAt,
		}
		if message.Compaction != nil {
			projected.Compaction = &ipc.MessageCompaction{
				Replaces: message.Compaction.Replaces, SourceHashes: message.Compaction.SourceHashes,
				TokensBefore: message.Compaction.TokensBefore, TokensAfter: message.Compaction.TokensAfter,
				Budget: message.Compaction.Budget, Threshold: message.Compaction.Threshold,
			}
		}
		conversation.Messages = append(conversation.Messages, projected)
	}
	return conversation
}
