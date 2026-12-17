package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	platformsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// BoardStoreSQLite persists PDD tasks and subtasks in the workspace SQLite database.
type BoardStoreSQLite struct {
	db *platformsqlite.DB
}

var _ board.Repository = (*BoardStoreSQLite)(nil)

// NewBoardStoreSQLite creates a SQLite-backed PDD board repository.
func NewBoardStoreSQLite(db *platformsqlite.DB) *BoardStoreSQLite {
	return &BoardStoreSQLite{db: db}
}

func (s *BoardStoreSQLite) UpsertTask(ctx context.Context, task board.Task) (board.Task, error) {
	if s == nil || s.db == nil {
		return board.Task{}, fmt.Errorf("board store: sqlite db is nil")
	}
	task.Slug = strings.TrimSpace(task.Slug)
	task.Title = strings.TrimSpace(task.Title)
	if task.Slug == "" {
		return board.Task{}, fmt.Errorf("board store: task slug is required")
	}
	if task.Title == "" {
		task.Title = task.Slug
	}
	if task.ID == "" {
		task.ID = "task-" + task.Slug
	}
	if task.Status == "" {
		task.Status = board.TaskStatusPlan
	}
	if !task.Status.Valid() {
		return board.Task{}, fmt.Errorf("board store: invalid task status %q (want plan, progress, review or done)", task.Status)
	}
	now := time.Now().UTC()
	if task.CreatedAt.IsZero() {
		task.CreatedAt = now
	}
	task.UpdatedAt = now

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO tasks (id, slug, title, plan_markdown, status, chat_session_id, lineage_id, review_verdict, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(slug) DO UPDATE SET
			title = excluded.title,
			plan_markdown = CASE WHEN excluded.plan_markdown != '' THEN excluded.plan_markdown ELSE tasks.plan_markdown END,
			status = excluded.status,
			chat_session_id = CASE WHEN excluded.chat_session_id != '' THEN excluded.chat_session_id ELSE tasks.chat_session_id END,
			lineage_id = CASE WHEN excluded.lineage_id != '' THEN excluded.lineage_id ELSE tasks.lineage_id END,
			review_verdict = CASE WHEN excluded.review_verdict != '' THEN excluded.review_verdict ELSE tasks.review_verdict END,
			updated_at = excluded.updated_at`,
		task.ID, task.Slug, task.Title, task.PlanMarkdown, string(task.Status),
		task.ChatSessionID, task.LineageID, task.ReviewVerdict, task.CreatedAt.UTC(), task.UpdatedAt.UTC(),
	)
	if err != nil {
		return board.Task{}, fmt.Errorf("board store: upsert task %q: %w", task.Slug, err)
	}
	return s.GetTaskBySlug(ctx, task.Slug)
}

func (s *BoardStoreSQLite) GetTaskBySlug(ctx context.Context, slug string) (board.Task, error) {
	if s == nil || s.db == nil {
		return board.Task{}, fmt.Errorf("board store: sqlite db is nil")
	}
	// One read transaction keeps the task row and its subtasks consistent:
	// without it a concurrent subtask write could be observed half-applied.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return board.Task{}, fmt.Errorf("board store: begin read transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var t board.Task
	var status string
	err = tx.QueryRowContext(ctx, `
		SELECT id, slug, title, plan_markdown, status, chat_session_id, lineage_id, review_verdict, created_at, updated_at
		FROM tasks WHERE slug = ?`, slug,
	).Scan(&t.ID, &t.Slug, &t.Title, &t.PlanMarkdown, &status, &t.ChatSessionID, &t.LineageID, &t.ReviewVerdict, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return board.Task{}, fmt.Errorf("board store: get task %q: %w", slug, board.ErrTaskNotFound)
	}
	if err != nil {
		return board.Task{}, fmt.Errorf("board store: get task %q: %w", slug, err)
	}
	t.Status = board.TaskStatus(status)
	subs, err := listSubtasks(ctx, tx, t.ID)
	if err != nil {
		return board.Task{}, err
	}
	if err := tx.Commit(); err != nil {
		return board.Task{}, fmt.Errorf("board store: commit read transaction: %w", err)
	}
	t.Subtasks = subs
	return t, nil
}

func (s *BoardStoreSQLite) ListTasks(ctx context.Context, status board.TaskStatus) ([]board.Task, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("board store: sqlite db is nil")
	}
	query := `SELECT id, slug, title, plan_markdown, status, chat_session_id, lineage_id, review_verdict, created_at, updated_at FROM tasks`
	var args []any
	if status != "" {
		query += ` WHERE status = ?`
		args = append(args, string(status))
	}
	query += ` ORDER BY updated_at DESC`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("board store: list tasks: %w", err)
	}
	defer rows.Close()

	out := []board.Task{}
	for rows.Next() {
		var t board.Task
		var st string
		if err := rows.Scan(&t.ID, &t.Slug, &t.Title, &t.PlanMarkdown, &st, &t.ChatSessionID, &t.LineageID, &t.ReviewVerdict, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, fmt.Errorf("board store: scan task: %w", err)
		}
		t.Status = board.TaskStatus(st)
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *BoardStoreSQLite) UpsertSubtask(ctx context.Context, sub board.Subtask) (board.Subtask, error) {
	if s == nil || s.db == nil {
		return board.Subtask{}, fmt.Errorf("board store: sqlite db is nil")
	}
	if strings.TrimSpace(sub.TaskID) == "" {
		return board.Subtask{}, fmt.Errorf("board store: subtask task_id is required")
	}
	if strings.TrimSpace(sub.Title) == "" {
		return board.Subtask{}, fmt.Errorf("board store: subtask title is required")
	}
	if sub.ID == "" {
		sub.ID = fmt.Sprintf("%s-sub-%d", sub.TaskID, sub.Seq)
	}
	if sub.Role == "" {
		sub.Role = "implementer"
	}
	if sub.Status == "" {
		sub.Status = board.SubtaskStatusPending
	}
	now := time.Now().UTC()
	if sub.CreatedAt.IsZero() {
		sub.CreatedAt = now
	}
	sub.UpdatedAt = now

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO subtasks (id, task_id, seq, title, description, role, status, job_id, step_id, evidence, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			title = excluded.title,
			description = excluded.description,
			role = excluded.role,
			status = excluded.status,
			job_id = CASE WHEN excluded.job_id != '' THEN excluded.job_id ELSE subtasks.job_id END,
			step_id = CASE WHEN excluded.step_id != '' THEN excluded.step_id ELSE subtasks.step_id END,
			evidence = CASE WHEN excluded.evidence != '' THEN excluded.evidence ELSE subtasks.evidence END,
			updated_at = excluded.updated_at`,
		sub.ID, sub.TaskID, sub.Seq, sub.Title, sub.Description, sub.Role,
		string(sub.Status), sub.JobID, sub.StepID, sub.Evidence, sub.CreatedAt.UTC(), sub.UpdatedAt.UTC(),
	)
	if err != nil {
		return board.Subtask{}, fmt.Errorf("board store: upsert subtask %q: %w", sub.ID, err)
	}
	return sub, nil
}

func (s *BoardStoreSQLite) ListSubtasks(ctx context.Context, taskID string) ([]board.Subtask, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("board store: sqlite db is nil")
	}
	return listSubtasks(ctx, s.db, taskID)
}

// subtaskQuerier is the subset of *sql.DB/*sql.Tx listSubtasks needs, so the
// same query runs inside GetTaskBySlug's read transaction.
type subtaskQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func listSubtasks(ctx context.Context, q subtaskQuerier, taskID string) ([]board.Subtask, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT id, task_id, seq, title, description, role, status, job_id, step_id, evidence, created_at, updated_at
		FROM subtasks WHERE task_id = ? ORDER BY seq ASC`, taskID)
	if err != nil {
		return nil, fmt.Errorf("board store: list subtasks for %q: %w", taskID, err)
	}
	defer rows.Close()

	out := []board.Subtask{}
	for rows.Next() {
		var sub board.Subtask
		var st string
		if err := rows.Scan(&sub.ID, &sub.TaskID, &sub.Seq, &sub.Title, &sub.Description, &sub.Role, &st, &sub.JobID, &sub.StepID, &sub.Evidence, &sub.CreatedAt, &sub.UpdatedAt); err != nil {
			return nil, fmt.Errorf("board store: scan subtask: %w", err)
		}
		sub.Status = board.SubtaskStatus(st)
		out = append(out, sub)
	}
	return out, rows.Err()
}
