package delegation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/pdd"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
)

func TestResolveTicketAcceptsPDDSlugAndPathAcrossColumns(t *testing.T) {
	tests := []struct {
		name      string
		column    string
		reference string
	}{
		{name: "slug in plan", column: "plan", reference: "pdd-kanban-canonical-columns"},
		{name: "path in progress", column: "progress", reference: "pdd/progress/pdd-kanban-canonical-columns.md"},
		{name: "path in review", column: "review", reference: "pdd/review/pdd-kanban-canonical-columns.md"},
		{name: "path in archive", column: "archive", reference: "pdd/archive/pdd-kanban-canonical-columns.md"},
		{name: "legacy active path", column: "active", reference: "pdd/active/pdd-kanban-canonical-columns.md"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "pdd", test.column, "pdd-kanban-canonical-columns.md")
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			const content = "# Plan: Canonical columns\n\nS1: one living document\n\n## 7. Archivos afectados\n- internal/allowed/\n"
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}

			config := runner.DelegateConfig{WorkspaceDir: root, WorkspaceFiles: workspaceFilesOS{}}
			resolved, err := resolveTicket(t.Context(), config, DelegateRequest{Ticket: test.reference})
			if err != nil {
				t.Fatalf("resolveTicket(%q): %v", test.reference, err)
			}
			ticket, policy := resolved.Entry, resolved.Policy
			if ticket == nil || !strings.Contains(ticket.Body, "S1: one living document") {
				t.Fatalf("resolved ticket = %+v, want full PDD document", ticket)
			}
			if policy == nil || len(policy.DeclaredFiles) != 1 || policy.DeclaredFiles[0] != "internal/allowed" {
				t.Errorf("PDD gate policy = %+v, want the Section 7 declaration", policy)
			}
			if resolved.Frozen == nil || resolved.Frozen.Representation != pdd.RepresentationMarkdown || resolved.Frozen.PlanHash == "" {
				t.Errorf("frozen task = %+v, want a markdown snapshot with a plan hash", resolved.Frozen)
			}
		})
	}
}

func TestResolveTicketReportsUnavailableWorkspaceFilesForPDDReference(t *testing.T) {
	_, err := resolveTicket(t.Context(), runner.DelegateConfig{WorkspaceDir: t.TempDir()}, DelegateRequest{Ticket: "pdd/plan/example.md"})
	if !errors.Is(err, runner.ErrPortUnavailable) {
		t.Fatalf("resolveTicket() error = %v, want ErrPortUnavailable", err)
	}
}

func TestResolveTicketReportsUnavailableWorkspaceForPDDReference(t *testing.T) {
	_, err := resolveTicket(t.Context(), runner.DelegateConfig{WorkspaceFiles: workspaceFilesOS{}}, DelegateRequest{Ticket: "pdd/plan/example.md"})
	if !errors.Is(err, runner.ErrPortUnavailable) {
		t.Fatalf("resolveTicket() error = %v, want ErrPortUnavailable", err)
	}
}

type fixedPDDTaskReader struct {
	task pdd.Task
	err  error
}

func (r fixedPDDTaskReader) GetTaskBySlug(context.Context, string) (pdd.Task, error) {
	return r.task, r.err
}

func TestResolveTicketPrefersMarkdownOverSQLiteMirror(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "pdd", "progress", "dual.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# Plan: Living\n\nStatus: progress\n\nNEW body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := runner.DelegateConfig{WorkspaceDir: root, WorkspaceFiles: workspaceFilesOS{}, PDDTasks: fixedPDDTaskReader{
		task: pdd.Task{Slug: "dual", PlanMarkdown: "OLD body", Status: pdd.TaskStatusProgress},
	}}
	resolved, err := resolveTicket(t.Context(), cfg, DelegateRequest{Ticket: "dual"})
	if err != nil || resolved.Frozen == nil || resolved.Frozen.Representation != pdd.RepresentationMarkdown ||
		resolved.Entry == nil || !strings.Contains(resolved.Entry.Body, "NEW body") {
		t.Fatalf("markdown-first = %+v, %v; want the markdown body", resolved, err)
	}
}
