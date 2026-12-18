package board

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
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
	// ImportTasks applies a markdown import atomically: any conflict aborts
	// every row (ADR 0033 D10).
	ImportTasks(ctx context.Context, tasks []Task) error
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

// ImportPDDMarkdown imports the living columns atomically; the document is
// authoritative (ADR 0033 D2/D10).
func ImportPDDMarkdown(ctx context.Context, repo Repository, workspaceDir string) (ImportResult, error) {
	docs, err := readPDDDocuments(workspaceDir)
	if err != nil {
		return ImportResult{}, err
	}

	res := ImportResult{Slugs: []string{}}
	tasks := make([]Task, 0, len(docs))
	for _, doc := range docs {
		status, err := pdddomain.DocumentStatus(doc.content)
		if err == nil && status != "" && status != string(doc.status) {
			err = fmt.Errorf("Status %q disagrees with column %q", status, doc.column)
		}
		if err == nil {
			_, err = pdddomain.DocumentRevision(doc.content)
		}
		if err != nil {
			return res, fmt.Errorf("import-pdd: %s: %w", doc.path, err)
		}
		if status == "" {
			status = string(doc.status)
		}
		now := time.Now().UTC()
		tasks = append(tasks, Task{
			ID:           "task-" + doc.slug,
			Slug:         doc.slug,
			Title:        extractMarkdownTitle(string(doc.content), doc.slug),
			PlanMarkdown: string(doc.content),
			Status:       TaskStatus(status),
			CreatedAt:    now,
			UpdatedAt:    now,
		})
		res.Slugs = append(res.Slugs, doc.slug)
	}
	if err := repo.ImportTasks(ctx, tasks); err != nil {
		return res, fmt.Errorf("import-pdd: %w", err)
	}
	res.Imported = len(tasks)
	return res, nil
}

type pddDocument struct {
	slug    string
	path    string
	column  string
	status  TaskStatus
	content []byte
}

// readPDDDocuments reads the four living columns, rejecting a slug that
// appears in more than one of them instead of letting the last column win.
func readPDDDocuments(workspaceDir string) ([]pddDocument, error) {
	columns := []struct {
		dir    string
		status TaskStatus
	}{{"plan", TaskStatusPlan}, {"progress", TaskStatusProgress}, {"review", TaskStatusReview}, {"archive", TaskStatusDone}}
	seen := make(map[string]string)
	var docs []pddDocument
	for _, col := range columns {
		dir := filepath.Join(workspaceDir, "pdd", col.dir)
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("import-pdd: read %s: %w", dir, err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
				continue
			}
			slug := strings.TrimSuffix(entry.Name(), ".md")
			rel := filepath.ToSlash(filepath.Join("pdd", col.dir, entry.Name()))
			if other, ok := seen[slug]; ok {
				return nil, fmt.Errorf("import-pdd: slug %q appears in both %s and %s; keep one living document", slug, other, rel)
			}
			seen[slug] = rel
			raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			if err != nil {
				return nil, fmt.Errorf("import-pdd: read %s: %w", rel, err)
			}
			docs = append(docs, pddDocument{slug: slug, path: rel, column: col.dir, status: col.status, content: raw})
		}
	}
	return docs, nil
}

func extractMarkdownTitle(md, fallback string) string {
	for _, line := range strings.Split(md, "\n") {
		title := strings.TrimPrefix(strings.TrimSpace(line), "# ")
		if title != strings.TrimSpace(line) {
			if title = strings.TrimPrefix(title, "Plan: "); title != "" {
				return title
			}
		}
	}
	return fallback
}

type ExportResult struct {
	Exported int      `json:"exported"`
	Files    []string `json:"files"`
}

// ExportPDDMarkdown writes the next revision of each living document,
// refusing a divergent Status and never creating a second document (ADR 0033
// D2/D10).
func ExportPDDMarkdown(ctx context.Context, repo Repository, workspaceDir, slug string, expected *int64) (ExportResult, error) {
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
		tasks = list
	}
	if expected != nil && len(tasks) > 1 {
		return ExportResult{}, fmt.Errorf("export-pdd: --expected-revision requires a single --slug")
	}

	res := ExportResult{Files: []string{}}
	for _, t := range tasks {
		relPath, content, found, err := findPDDDocument(workspaceDir, t.Slug)
		if err != nil {
			return res, err
		}
		if !found {
			relPath = filepath.ToSlash(filepath.Join("pdd", statusToColumnDir(t.Status), t.Slug+".md"))
			content = []byte(renderTaskMarkdown(t))
		}
		docStatus, err := pdddomain.DocumentStatus(content)
		if err != nil {
			return res, fmt.Errorf("export-pdd: %s: %w", relPath, err)
		}
		if docStatus != "" && docStatus != string(t.Status) {
			return res, fmt.Errorf("export-pdd: task %q: document Status %q differs from mirror Status %q; import or move the document first", t.Slug, docStatus, t.Status)
		}
		current, err := pdddomain.DocumentRevision(content)
		if err != nil {
			return res, fmt.Errorf("export-pdd: %s: %w", relPath, err)
		}
		if expected != nil && *expected != current {
			return res, &pdddomain.RevisionConflictError{Slug: t.Slug, Representation: pdddomain.RepresentationMarkdown, Expected: *expected, Actual: current}
		}
		next, err := pdddomain.RewriteStatusAndRevision(content, string(t.Status), current+1)
		if err != nil {
			return res, fmt.Errorf("export-pdd: %s: %w", relPath, err)
		}
		fullPath := filepath.Join(workspaceDir, filepath.FromSlash(relPath))
		if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
			return res, fmt.Errorf("export-pdd: mkdir %s: %w", relPath, err)
		}
		if err := os.WriteFile(fullPath, next, 0o644); err != nil {
			return res, fmt.Errorf("export-pdd: write %s: %w", relPath, err)
		}
		res.Exported++
		res.Files = append(res.Files, relPath)
	}
	return res, nil
}

// FindLivingDocument locates the single living document of a slug in the four
// canonical columns. It is the read side the refinement projection uses to
// find the authoritative markdown before a locked CAS write.
func FindLivingDocument(workspaceDir, slug string) (path string, content []byte, found bool, err error) {
	return findPDDDocument(workspaceDir, slug)
}

// findPDDDocument locates the single living document of a slug.
func findPDDDocument(workspaceDir, slug string) (string, []byte, bool, error) {
	var foundPath string
	var foundContent []byte
	for _, column := range []string{"plan", "progress", "review", "archive"} {
		rel := filepath.ToSlash(filepath.Join("pdd", column, slug+".md"))
		raw, err := os.ReadFile(filepath.Join(workspaceDir, filepath.FromSlash(rel)))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", nil, false, fmt.Errorf("export-pdd: read %s: %w", rel, err)
		}
		if foundPath != "" {
			return "", nil, false, fmt.Errorf("export-pdd: slug %q has documents in both %s and %s; keep one", slug, foundPath, rel)
		}
		foundPath, foundContent = rel, raw
	}
	return foundPath, foundContent, foundPath != "", nil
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

// renderTaskMarkdown returns the mirror content of a task (never appends
// board-owned sections to the living document, A34 audit G9).
func renderTaskMarkdown(t Task) string {
	if strings.TrimSpace(t.PlanMarkdown) != "" {
		return strings.TrimRight(t.PlanMarkdown, "\n") + "\n"
	}
	return fmt.Sprintf("# Plan: %s\n\nStatus: %s\n", t.Title, t.Status)
}
