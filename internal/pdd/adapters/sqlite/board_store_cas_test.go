package sqlite

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	platformsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func openBoardStore(t *testing.T) (*BoardStoreSQLite, context.Context) {
	t.Helper()
	db, err := platformsqlite.Open(filepath.Join(t.TempDir(), "pandorx.db"), platformsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return NewBoardStoreSQLite(db), context.Background()
}

func TestUpsertTaskCAS(t *testing.T) {
	repo, ctx := openBoardStore(t)
	created, err := repo.UpsertTask(ctx, board.Task{Slug: "cas", Title: "CAS", Status: board.TaskStatusPlan})
	if err != nil || created.Revision != 1 {
		t.Fatalf("create = %+v, %v; want revision 1", created, err)
	}
	if _, err := repo.UpsertTask(ctx, board.Task{Slug: "cas", Title: "Blind"}); err == nil || !strings.Contains(err.Error(), "--expected-revision 1") {
		t.Fatalf("blind write = %v, want the current revision in the error", err)
	}

	// Two writers with the same expectation: one wins, the other sees actual.
	expected := int64(1)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = repo.UpsertTask(ctx, board.Task{Slug: "cas", Title: fmt.Sprintf("writer-%d", i), ExpectedRevision: &expected})
		}(i)
	}
	wg.Wait()
	wins, conflicts := 0, 0
	for _, err := range errs {
		var conflict *pdddomain.RevisionConflictError
		switch {
		case err == nil:
			wins++
		case errors.As(err, &conflict) && conflict.Expected == 1 && conflict.Actual == 2:
			conflicts++
		default:
			t.Fatalf("unexpected writer error: %v", err)
		}
	}
	if wins != 1 || conflicts != 1 {
		t.Fatalf("wins=%d conflicts=%d, want exactly one of each", wins, conflicts)
	}

	// A no-op keeps the revision; a legacy row (0) accepts expected 0.
	loaded, _ := repo.GetTaskBySlug(ctx, "cas")
	current := loaded.Revision
	if noop, err := repo.UpsertTask(ctx, board.Task{Slug: "cas", Title: loaded.Title, Status: loaded.Status, ExpectedRevision: &current}); err != nil || noop.Revision != current {
		t.Fatalf("no-op = %+v, %v; want revision %d unchanged", noop, err, current)
	}
}

func TestImportTasksIsAtomic(t *testing.T) {
	repo, ctx := openBoardStore(t)
	if _, err := repo.UpsertTask(ctx, board.Task{Slug: "kept", Title: "Kept", Status: board.TaskStatusPlan}); err != nil {
		t.Fatal(err)
	}
	if err := repo.ImportTasks(ctx, []board.Task{
		{Slug: "kept", Title: "Changed", Status: board.TaskStatusProgress},
		{Slug: "invalid", Title: "Invalid", Status: board.TaskStatus("blocked")},
	}); err == nil {
		t.Fatal("import with an invalid row succeeded, want it to abort")
	}
	if loaded, err := repo.GetTaskBySlug(ctx, "kept"); err != nil || loaded.Title != "Kept" || loaded.Revision != 1 {
		t.Fatalf("partial import: %+v, %v; want kept unchanged at revision 1", loaded, err)
	}
	if _, err := repo.GetTaskBySlug(ctx, "invalid"); !errors.Is(err, board.ErrTaskNotFound) {
		t.Fatalf("invalid row was partially imported: %v", err)
	}
}

func TestExportPDDGuardsDocument(t *testing.T) {
	repo, ctx := openBoardStore(t)
	ws := t.TempDir()
	if _, err := repo.UpsertTask(ctx, board.Task{Slug: "exp", Title: "Exp", Status: board.TaskStatusProgress}); err != nil {
		t.Fatal(err)
	}
	planPath := filepath.Join(ws, "pdd", "plan", "exp.md")
	if err := os.MkdirAll(filepath.Dir(planPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planPath, []byte("# Exp\nStatus: progress\nRevision: 4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := board.ExportPDDMarkdown(ctx, repo, ws, "exp", nil)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws, "pdd", "progress", "exp.md")); !os.IsNotExist(err) {
		t.Fatalf("export created a second document: %v", err)
	}
	content, _ := os.ReadFile(planPath)
	if !strings.Contains(string(content), "Revision: 5") || len(res.Files) != 1 {
		t.Fatalf("plan document = %q files=%v, want revision 5 in the existing document", content, res.Files)
	}
	// A divergent Status is refused without touching the document.
	divergent := strings.Replace(string(content), "Status: progress", "Status: review", 1)
	if err := os.WriteFile(planPath, []byte(divergent), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := board.ExportPDDMarkdown(ctx, repo, ws, "exp", nil); err == nil || !strings.Contains(err.Error(), "differs from mirror Status") {
		t.Fatalf("divergent export error = %v, want a conflict", err)
	}
	if after, _ := os.ReadFile(planPath); string(after) != divergent {
		t.Fatalf("divergent document rewritten: %q", after)
	}
}
