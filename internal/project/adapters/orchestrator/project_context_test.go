package orchestrator_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/project/adapters/orchestrator"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/worklog"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// newRepository opens the memory of a project over a temporary database,
// the way the CLI does it.
func newRepository(t *testing.T) *projectsqlite.ProjectRepositorySQLite {
	t.Helper()
	db, err := platsqlite.Open(filepath.Join(t.TempDir(), "pandorx.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return projectsqlite.NewProjectRepositorySQLite(db)
}

// TestProjectContextOfAProjectThatDecidedNothingIsEmpty pins that a project
// with no decisions and no work says nothing, instead of failing or padding
// the context with empty sections.
func TestProjectContextOfAProjectThatDecidedNothingIsEmpty(t *testing.T) {
	repo := newRepository(t)
	provider := orchestrator.NewProjectContext(repo, repo)

	got, err := provider.ProjectContext(context.Background())
	if err != nil {
		t.Fatalf("ProjectContext: %v", err)
	}
	if got != "" {
		t.Fatalf("context = %q, want it empty", got)
	}
}

// TestProjectContextCarriesTheProfileAndTheWork pins that the agent receives
// both halves of the memory of the project: the decisions it took and the
// work that is still open.
func TestProjectContextCarriesTheProfileAndTheWork(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()

	key, err := project.StageKey(project.StageSystemNature)
	if err != nil {
		t.Fatalf("StageKey: %v", err)
	}
	decision := &project.Decision{
		ID:       key,
		Category: project.CategoryDecision,
		Stage:    project.StageSystemNature,
		Title:    "Backend API",
		Content:  "Backend API",
		Source:   project.ProvenanceUser,
	}
	if err := repo.PutDecision(ctx, decision); err != nil {
		t.Fatalf("PutDecision: %v", err)
	}

	entry := &project.WorkLogEntry{
		ID:     project.NewWorkLogEntryID(),
		Kind:   project.WorkKindTask,
		Title:  "add the /ping endpoint",
		Status: project.WorkStatusOpen,
	}
	if _, err := worklog.NewService(repo).Record(ctx, entry); err != nil {
		t.Fatalf("Record: %v", err)
	}

	provider := orchestrator.NewProjectContext(repo, repo)
	got, err := provider.ProjectContext(ctx)
	if err != nil {
		t.Fatalf("ProjectContext: %v", err)
	}
	for _, want := range []string{
		"# Project profile",
		"Backend API",
		"# Where the work stands",
		"add the /ping endpoint",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("the context does not carry %q:\n%s", want, got)
		}
	}
}
