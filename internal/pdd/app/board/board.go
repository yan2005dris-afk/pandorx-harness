package board

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrTaskNotFound indicates that the requested slug has no board entry.
var ErrTaskNotFound = errors.New("PDD task not found")

// TaskStatus is the canonical lifecycle state of a parent PDD task.
type TaskStatus string

const (
	TaskStatusPlan     TaskStatus = "plan"
	TaskStatusProgress TaskStatus = "progress"
	TaskStatusReview   TaskStatus = "review"
	TaskStatusDone     TaskStatus = "done"
)

// Valid reports whether the status is one of the canonical parent-task states.
func (s TaskStatus) Valid() bool {
	switch s {
	case TaskStatusPlan, TaskStatusProgress, TaskStatusReview, TaskStatusDone:
		return true
	default:
		return false
	}
}

// SubtaskStatus is the execution state of a subtask (intentionally no review state).
type SubtaskStatus string

const (
	SubtaskStatusPending    SubtaskStatus = "pending"
	SubtaskStatusInProgress SubtaskStatus = "in_progress"
	SubtaskStatusDone       SubtaskStatus = "done"
	SubtaskStatusFailed     SubtaskStatus = "failed"
	SubtaskStatusSkipped    SubtaskStatus = "skipped"
)

// Task represents a parent PDD work item stored in SQLite.
type Task struct {
	ID            string     `json:"id"`
	Slug          string     `json:"slug"`
	Title         string     `json:"title"`
	PlanMarkdown  string     `json:"plan_markdown,omitempty"`
	Status        TaskStatus `json:"status"`
	ChatSessionID string     `json:"chat_session_id,omitempty"`
	LineageID     string     `json:"lineage_id,omitempty"`
	ReviewVerdict string     `json:"review_verdict,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	// Revision is the mirror's CAS counter (ADR 0033 D3).
	Revision int64 `json:"revision"`
	// ExpectedRevision is the CAS precondition of a write; it is never persisted.
	ExpectedRevision *int64    `json:"-"`
	Subtasks         []Subtask `json:"subtasks,omitempty"`
}

// Subtask represents one bounded execution unit under a parent Task.
type Subtask struct {
	ID          string        `json:"id"`
	TaskID      string        `json:"task_id"`
	Seq         int           `json:"seq"`
	Title       string        `json:"title"`
	Description string        `json:"description,omitempty"`
	Role        string        `json:"role"`
	Status      SubtaskStatus `json:"status"`
	JobID       string        `json:"job_id,omitempty"`
	StepID      string        `json:"step_id,omitempty"`
	Evidence    string        `json:"evidence,omitempty"`
	CreatedAt   time.Time     `json:"created_at"`
	UpdatedAt   time.Time     `json:"updated_at"`
	// ExpectedRevision is the parent task revision guarding this write.
	ExpectedRevision *int64 `json:"-"`
}

// Repository persists and queries SQLite PDD tasks and subtasks.
type Repository interface {
	UpsertTask(ctx context.Context, task Task) (Task, error)
	GetTaskBySlug(ctx context.Context, slug string) (Task, error)
	ListTasks(ctx context.Context, status TaskStatus) ([]Task, error)
	UpsertSubtask(ctx context.Context, sub Subtask) (Subtask, error)
	ListSubtasks(ctx context.Context, taskID string) ([]Subtask, error)
}

// AllRequiredSubtasksDone reports whether all non-skipped subtasks are done,
// indicating the parent task is ready for its single 4-lens review pass.
func AllRequiredSubtasksDone(subtasks []Subtask) bool {
	if len(subtasks) == 0 {
		return false
	}
	for _, s := range subtasks {
		if s.Status == SubtaskStatusSkipped {
			continue
		}
		if s.Status != SubtaskStatusDone {
			return false
		}
	}
	return true
}

// ImportResult summarizes a pandorx task import-pdd run.
type ImportResult struct {
	Imported int      `json:"imported"`
	Slugs    []string `json:"slugs"`
}

// ImportPDDMarkdown imports existing pdd/plan|progress|review|archive/*.md files into SQLite idempotently.
func ImportPDDMarkdown(ctx context.Context, repo Repository, workspaceDir string) (ImportResult, error) {
	columns := []struct {
		dir    string
		status TaskStatus
	}{
		{"plan", TaskStatusPlan},
		{"progress", TaskStatusProgress},
		{"review", TaskStatusReview},
		{"archive", TaskStatusDone},
	}

	res := ImportResult{Slugs: []string{}}
	for _, col := range columns {
		dir := filepath.Join(workspaceDir, "pdd", col.dir)
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return res, fmt.Errorf("import-pdd: read %s: %w", dir, err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
				continue
			}
			slug := strings.TrimSuffix(entry.Name(), ".md")
			raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			if err != nil {
				return res, fmt.Errorf("import-pdd: read %s: %w", entry.Name(), err)
			}
			content := string(raw)
			title := extractMarkdownTitle(content, slug)
			now := time.Now().UTC()
			if _, err := repo.UpsertTask(ctx, Task{
				ID:           "task-" + slug,
				Slug:         slug,
				Title:        title,
				PlanMarkdown: content,
				Status:       col.status,
				CreatedAt:    now,
				UpdatedAt:    now,
			}); err != nil {
				return res, fmt.Errorf("import-pdd: upsert %s: %w", slug, err)
			}
			res.Imported++
			res.Slugs = append(res.Slugs, slug)
		}
	}
	return res, nil
}

func extractMarkdownTitle(md, fallback string) string {
	for _, line := range strings.Split(md, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# ") {
			title := strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
			title = strings.TrimPrefix(title, "Plan: ")
			if title != "" {
				return title
			}
		}
	}
	return fallback
}

// ExportResult summarizes a pandorx task export-pdd run.
type ExportResult struct {
	Exported int      `json:"exported"`
	Files    []string `json:"files"`
}

// ExportPDDMarkdown exports tasks (and their subtasks) from SQLite to pdd/<column>/<slug>.md.
// When slug is non-empty, only that task is exported; otherwise all tasks are exported.
func ExportPDDMarkdown(ctx context.Context, repo Repository, workspaceDir, slug string) (ExportResult, error) {
	var tasks []Task
	if strings.TrimSpace(slug) != "" {
		t, err := repo.GetTaskBySlug(ctx, strings.TrimSpace(slug))
		if err != nil {
			return ExportResult{}, fmt.Errorf("export-pdd: %w", err)
		}
		tasks = []Task{t}
	} else {
		list, err := repo.ListTasks(ctx, "")
		if err != nil {
			return ExportResult{}, fmt.Errorf("export-pdd: %w", err)
		}
		for _, item := range list {
			subs, err := repo.ListSubtasks(ctx, item.ID)
			if err != nil {
				return ExportResult{}, fmt.Errorf("export-pdd: list subtasks %s: %w", item.Slug, err)
			}
			item.Subtasks = subs
			tasks = append(tasks, item)
		}
	}

	res := ExportResult{Files: []string{}}
	for _, t := range tasks {
		col := statusToColumnDir(t.Status)
		dir := filepath.Join(workspaceDir, "pdd", col)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return res, fmt.Errorf("export-pdd: mkdir %s: %w", dir, err)
		}
		relPath := filepath.ToSlash(filepath.Join("pdd", col, t.Slug+".md"))
		content := renderTaskMarkdown(t)
		if err := os.WriteFile(filepath.Join(dir, t.Slug+".md"), []byte(content), 0o644); err != nil {
			return res, fmt.Errorf("export-pdd: write %s: %w", relPath, err)
		}
		res.Exported++
		res.Files = append(res.Files, relPath)
	}
	return res, nil
}

func statusToColumnDir(status TaskStatus) string {
	switch status {
	case TaskStatusProgress:
		return "progress"
	case TaskStatusReview:
		return "review"
	case TaskStatusDone:
		return "archive"
	default:
		return "plan"
	}
}

func renderTaskMarkdown(t Task) string {
	var b strings.Builder
	if strings.TrimSpace(t.PlanMarkdown) != "" {
		b.WriteString(strings.TrimRight(t.PlanMarkdown, "\n"))
		b.WriteString("\n")
	} else {
		b.WriteString(fmt.Sprintf("# Plan: %s\n\nStatus: %s\n", t.Title, t.Status))
	}
	if len(t.Subtasks) > 0 {
		b.WriteString("\n## Subtasks (SQLite)\n\n")
		for _, sub := range t.Subtasks {
			b.WriteString(fmt.Sprintf("- %d. [%s] %s (%s)", sub.Seq, sub.Status, sub.Title, sub.Role))
			if strings.TrimSpace(sub.Evidence) != "" {
				b.WriteString(" — " + strings.TrimSpace(sub.Evidence))
			}
			b.WriteString("\n")
		}
	}
	if strings.TrimSpace(t.ReviewVerdict) != "" {
		b.WriteString(fmt.Sprintf("\n## Veredicto\n\n- Dictamen: %s\n", strings.TrimSpace(t.ReviewVerdict)))
	}
	return b.String()
}
