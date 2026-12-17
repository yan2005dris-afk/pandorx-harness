package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	platformsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

const (
	taskColumns    = `id, slug, title, plan_markdown, status, chat_session_id, lineage_id, review_verdict, created_at, updated_at, revision`
	subtaskColumns = `id, task_id, seq, title, description, role, status, job_id, step_id, evidence, created_at, updated_at`
)

// BoardStoreSQLite persists PDD tasks and subtasks in the workspace SQLite database.
type BoardStoreSQLite struct{ db *platformsqlite.DB }

var _ board.Repository = (*BoardStoreSQLite)(nil)

// NewBoardStoreSQLite creates a SQLite-backed PDD board repository.
func NewBoardStoreSQLite(db *platformsqlite.DB) *BoardStoreSQLite {
	return &BoardStoreSQLite{db: db}
}

func (s *BoardStoreSQLite) UpsertTask(ctx context.Context, task board.Task) (board.Task, error) {
	if err := prepareTask(&task); err != nil {
		return board.Task{}, err
	}
	if s == nil || s.db == nil {
		return board.Task{}, fmt.Errorf("board store: sqlite db is nil")
	}
	if err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := upsertTaskTx(ctx, tx, task)
		return err
	}); err != nil {
		return board.Task{}, err
	}
	return s.GetTaskBySlug(ctx, task.Slug)
}

func prepareTask(task *board.Task) error {
	task.Slug = strings.TrimSpace(task.Slug)
	task.Title = strings.TrimSpace(task.Title)
	if task.Slug == "" {
		return fmt.Errorf("board store: task slug is required")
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
		return fmt.Errorf("board store: invalid task status %q (want plan, progress, review or done)", task.Status)
	}
	return nil
}

// upsertTaskTx is the single CAS write path for UpsertTask and import.
func upsertTaskTx(ctx context.Context, tx *sql.Tx, task board.Task) (board.Task, error) {
	current, err := getTaskTx(ctx, tx, "slug", task.Slug)
	if errors.Is(err, board.ErrTaskNotFound) {
		if task.ExpectedRevision != nil && *task.ExpectedRevision != 0 {
			return board.Task{}, revisionConflict(task.Slug, *task.ExpectedRevision, 0)
		}
		task.Revision = 1
		if task.CreatedAt.IsZero() {
			task.CreatedAt = time.Now().UTC()
		}
		task.UpdatedAt = time.Now().UTC()
		if _, err := tx.ExecContext(ctx, `INSERT INTO tasks (`+taskColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			task.ID, task.Slug, task.Title, task.PlanMarkdown, string(task.Status), task.ChatSessionID,
			task.LineageID, task.ReviewVerdict, task.CreatedAt.UTC(), task.UpdatedAt.UTC(), task.Revision); err != nil {
			return board.Task{}, fmt.Errorf("board store: insert task %q: %w", task.Slug, err)
		}
		return task, nil
	}
	if err != nil {
		return board.Task{}, err
	}
	if task.ExpectedRevision == nil {
		return board.Task{}, pdddomain.RevisionRequired(task.Slug, pdddomain.RepresentationSQLite, current.Revision)
	}
	if *task.ExpectedRevision != current.Revision {
		return board.Task{}, revisionConflict(task.Slug, *task.ExpectedRevision, current.Revision)
	}
	next := current
	next.Title, next.Status = task.Title, task.Status
	if task.PlanMarkdown != "" {
		next.PlanMarkdown = task.PlanMarkdown
	}
	if task.ChatSessionID != "" {
		next.ChatSessionID = task.ChatSessionID
	}
	if task.LineageID != "" {
		next.LineageID = task.LineageID
	}
	if task.ReviewVerdict != "" {
		next.ReviewVerdict = task.ReviewVerdict
	}
	if next.Title == current.Title && next.PlanMarkdown == current.PlanMarkdown && next.Status == current.Status &&
		next.ChatSessionID == current.ChatSessionID && next.LineageID == current.LineageID && next.ReviewVerdict == current.ReviewVerdict {
		return current, nil
	}
	next.Revision = current.Revision + 1
	next.UpdatedAt = time.Now().UTC()
	res, err := tx.ExecContext(ctx, `UPDATE tasks SET title = ?, plan_markdown = ?, status = ?, chat_session_id = ?, lineage_id = ?, review_verdict = ?, updated_at = ?, revision = ? WHERE slug = ? AND revision = ?`,
		next.Title, next.PlanMarkdown, string(next.Status), next.ChatSessionID, next.LineageID, next.ReviewVerdict,
		next.UpdatedAt.UTC(), next.Revision, task.Slug, current.Revision)
	if err != nil {
		return board.Task{}, fmt.Errorf("board store: update task %q: %w", task.Slug, err)
	}
	if affected, err := res.RowsAffected(); err != nil || affected != 1 {
		return board.Task{}, revisionConflict(task.Slug, current.Revision, current.Revision+1)
	}
	return next, nil
}

func revisionConflict(slug string, expected, actual int64) error {
	return &pdddomain.RevisionConflictError{Slug: slug, Representation: pdddomain.RepresentationSQLite, Expected: expected, Actual: actual}
}

func (s *BoardStoreSQLite) GetTaskBySlug(ctx context.Context, slug string) (board.Task, error) {
	if s == nil || s.db == nil {
		return board.Task{}, fmt.Errorf("board store: sqlite db is nil")
	}
	// One read transaction keeps the task row and its subtasks consistent.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return board.Task{}, fmt.Errorf("board store: begin read transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	t, err := getTaskTx(ctx, tx, "slug", slug)
	if err != nil {
		return board.Task{}, err
	}
	if t.Subtasks, err = listSubtasks(ctx, tx, t.ID); err != nil {
		return board.Task{}, err
	}
	if err := tx.Commit(); err != nil {
		return board.Task{}, fmt.Errorf("board store: commit read transaction: %w", err)
	}
	return t, nil
}

func getTaskTx(ctx context.Context, tx *sql.Tx, column, value string) (board.Task, error) {
	t, err := scanTask(tx.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM tasks WHERE `+column+` = ?`, value))
	if errors.Is(err, sql.ErrNoRows) {
		return board.Task{}, fmt.Errorf("board store: get task %q: %w", value, board.ErrTaskNotFound)
	}
	if err != nil {
		return board.Task{}, fmt.Errorf("board store: get task %q: %w", value, err)
	}
	return t, nil
}

type rowScanner interface{ Scan(dest ...any) error }

func scanTask(row rowScanner) (board.Task, error) {
	var t board.Task
	var status string
	err := row.Scan(&t.ID, &t.Slug, &t.Title, &t.PlanMarkdown, &status, &t.ChatSessionID,
		&t.LineageID, &t.ReviewVerdict, &t.CreatedAt, &t.UpdatedAt, &t.Revision)
	t.Status = board.TaskStatus(status)
	return t, err
}

func (s *BoardStoreSQLite) ListTasks(ctx context.Context, status board.TaskStatus) ([]board.Task, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("board store: sqlite db is nil")
	}
	query := `SELECT ` + taskColumns + ` FROM tasks`
	var args []any
	if status != "" {
		query += ` WHERE status = ?`
		args = append(args, string(status))
	}
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY updated_at DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("board store: list tasks: %w", err)
	}
	defer rows.Close()
	out := []board.Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, fmt.Errorf("board store: scan task: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ImportTasks applies every row in one transaction (ADR 0033 D10).
func (s *BoardStoreSQLite) ImportTasks(ctx context.Context, tasks []board.Task) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("board store: sqlite db is nil")
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		for _, task := range tasks {
			if err := prepareTask(&task); err != nil {
				return err
			}
			expected := int64(0)
			current, err := getTaskTx(ctx, tx, "slug", task.Slug)
			switch {
			case err == nil:
				expected = current.Revision
			case !errors.Is(err, board.ErrTaskNotFound):
				return err
			}
			task.ExpectedRevision = &expected
			if _, err := upsertTaskTx(ctx, tx, task); err != nil {
				return fmt.Errorf("import task %q: %w", task.Slug, err)
			}
		}
		return nil
	})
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

	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		parent, err := getTaskTx(ctx, tx, "id", sub.TaskID)
		if err != nil {
			return err
		}
		existing, found, err := getSubtaskTx(ctx, tx, sub.ID)
		if err != nil {
			return err
		}
		if found || sub.ExpectedRevision != nil {
			if sub.ExpectedRevision == nil {
				return pdddomain.RevisionRequired(parent.Slug, pdddomain.RepresentationSQLite, parent.Revision)
			}
			if *sub.ExpectedRevision != parent.Revision {
				return revisionConflict(parent.Slug, *sub.ExpectedRevision, parent.Revision)
			}
		}
		noop := found && existing.Seq == sub.Seq && existing.Title == sub.Title &&
			existing.Description == sub.Description && existing.Role == sub.Role && existing.Status == sub.Status &&
			(sub.JobID == "" || sub.JobID == existing.JobID) && (sub.StepID == "" || sub.StepID == existing.StepID) &&
			(sub.Evidence == "" || sub.Evidence == existing.Evidence)
		if noop {
			return nil
		}
		now := time.Now().UTC()
		if sub.CreatedAt.IsZero() {
			sub.CreatedAt = now
		}
		sub.UpdatedAt = now
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO subtasks (`+subtaskColumns+`)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				title = excluded.title, description = excluded.description, role = excluded.role, status = excluded.status,
				job_id = CASE WHEN excluded.job_id != '' THEN excluded.job_id ELSE subtasks.job_id END,
				step_id = CASE WHEN excluded.step_id != '' THEN excluded.step_id ELSE subtasks.step_id END,
				evidence = CASE WHEN excluded.evidence != '' THEN excluded.evidence ELSE subtasks.evidence END,
				updated_at = excluded.updated_at`,
			sub.ID, sub.TaskID, sub.Seq, sub.Title, sub.Description, sub.Role, string(sub.Status),
			sub.JobID, sub.StepID, sub.Evidence, sub.CreatedAt.UTC(), sub.UpdatedAt.UTC()); err != nil {
			return fmt.Errorf("board store: upsert subtask %q: %w", sub.ID, err)
		}
		res, err := tx.ExecContext(ctx, `UPDATE tasks SET revision = revision + 1, updated_at = ? WHERE id = ? AND revision = ?`,
			now, parent.ID, parent.Revision)
		if err != nil {
			return fmt.Errorf("board store: advance task %q revision: %w", parent.Slug, err)
		}
		if affected, err := res.RowsAffected(); err != nil || affected != 1 {
			return revisionConflict(parent.Slug, parent.Revision, parent.Revision+1)
		}
		return nil
	})
	if err != nil {
		return board.Subtask{}, err
	}
	return sub, nil
}

func getSubtaskTx(ctx context.Context, tx *sql.Tx, id string) (board.Subtask, bool, error) {
	var sub board.Subtask
	var status string
	err := tx.QueryRowContext(ctx, `SELECT `+subtaskColumns+` FROM subtasks WHERE id = ?`, id).Scan(
		&sub.ID, &sub.TaskID, &sub.Seq, &sub.Title, &sub.Description, &sub.Role, &status,
		&sub.JobID, &sub.StepID, &sub.Evidence, &sub.CreatedAt, &sub.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return board.Subtask{}, false, nil
	}
	if err != nil {
		return board.Subtask{}, false, fmt.Errorf("board store: get subtask %q: %w", id, err)
	}
	sub.Status = board.SubtaskStatus(status)
	return sub, true, nil
}

func (s *BoardStoreSQLite) ListSubtasks(ctx context.Context, taskID string) ([]board.Subtask, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("board store: sqlite db is nil")
	}
	return listSubtasks(ctx, s.db, taskID)
}

type subtaskQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func listSubtasks(ctx context.Context, q subtaskQuerier, taskID string) ([]board.Subtask, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+subtaskColumns+` FROM subtasks WHERE task_id = ? ORDER BY seq ASC`, taskID)
	if err != nil {
		return nil, fmt.Errorf("board store: list subtasks for %q: %w", taskID, err)
	}
	defer rows.Close()
	out := []board.Subtask{}
	for rows.Next() {
		var sub board.Subtask
		var status string
		if err := rows.Scan(&sub.ID, &sub.TaskID, &sub.Seq, &sub.Title, &sub.Description, &sub.Role, &status,
			&sub.JobID, &sub.StepID, &sub.Evidence, &sub.CreatedAt, &sub.UpdatedAt); err != nil {
			return nil, fmt.Errorf("board store: scan subtask: %w", err)
		}
		sub.Status = board.SubtaskStatus(status)
		out = append(out, sub)
	}
	return out, rows.Err()
}
