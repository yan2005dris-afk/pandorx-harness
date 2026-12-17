package sqlite

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	platformsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestBoardStoreSQLiteAndImportPDD(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "pandorx.db")
	db, err := platformsqlite.Open(dbPath, platformsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	repo := NewBoardStoreSQLite(db)
	ctx := context.Background()

	task, err := repo.UpsertTask(ctx, board.Task{
		Slug:   "demo-feature",
		Title:  "Demo Feature",
		Status: board.TaskStatusProgress,
	})
	if err != nil {
		t.Fatalf("UpsertTask: %v", err)
	}

	if _, err := repo.UpsertSubtask(ctx, board.Subtask{TaskID: task.ID, Seq: 1, Title: "WU1", Status: board.SubtaskStatusDone}); err != nil {
		t.Fatalf("UpsertSubtask 1: %v", err)
	}
	if _, err := repo.UpsertSubtask(ctx, board.Subtask{TaskID: task.ID, Seq: 2, Title: "WU2", Status: board.SubtaskStatusSkipped}); err != nil {
		t.Fatalf("UpsertSubtask 2: %v", err)
	}

	loaded, err := repo.GetTaskBySlug(ctx, "demo-feature")
	if err != nil {
		t.Fatalf("GetTaskBySlug: %v", err)
	}
	if !board.AllRequiredSubtasksDone(loaded.Subtasks) {
		t.Fatalf("expected all required subtasks done: %+v", loaded.Subtasks)
	}

	// Verify idempotent import-pdd
	ws := t.TempDir()
	planDir := filepath.Join(ws, "pdd", "plan")
	if err := os.MkdirAll(planDir, 0o755); err != nil {
		t.Fatalf("mkdir plan: %v", err)
	}
	if err := os.WriteFile(filepath.Join(planDir, "imported-slug.md"), []byte("# Plan: Imported Title\nStatus: plan\n"), 0o600); err != nil {
		t.Fatalf("write plan md: %v", err)
	}

	res, err := board.ImportPDDMarkdown(ctx, repo, ws)
	if err != nil {
		t.Fatalf("ImportPDDMarkdown: %v", err)
	}
	if res.Imported != 1 {
		t.Fatalf("expected 1 imported task, got %d", res.Imported)
	}
	imported, err := repo.GetTaskBySlug(ctx, "imported-slug")
	if err != nil || imported.Title != "Imported Title" || imported.Status != board.TaskStatusPlan {
		t.Fatalf("unexpected imported task: %+v err=%v", imported, err)
	}
}

func TestBoardStoreValidatesWrites(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "pandorx.db")
	db, err := platformsqlite.Open(dbPath, platformsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	repo := NewBoardStoreSQLite(db)
	ctx := context.Background()

	if _, err := repo.UpsertTask(ctx, board.Task{Slug: "invalid-status", Title: "Invalid", Status: board.TaskStatus("blocked")}); err == nil || !strings.Contains(err.Error(), "invalid task status") {
		t.Fatalf("UpsertTask with an unknown status error = %v, want invalid task status", err)
	}

	task, err := repo.UpsertTask(ctx, board.Task{Slug: "valid-status", Title: "Valid", Status: board.TaskStatusReview})
	if err != nil {
		t.Fatalf("UpsertTask: %v", err)
	}
	if _, err := repo.UpsertSubtask(ctx, board.Subtask{ID: "custom-a", TaskID: task.ID, Seq: 1, Title: "A"}); err != nil {
		t.Fatalf("UpsertSubtask first seq: %v", err)
	}
	if _, err := repo.UpsertSubtask(ctx, board.Subtask{ID: "custom-b", TaskID: task.ID, Seq: 1, Title: "B"}); err == nil {
		t.Fatal("UpsertSubtask with a duplicate (task_id, seq) succeeded, want the unique key to reject it")
	}
}
