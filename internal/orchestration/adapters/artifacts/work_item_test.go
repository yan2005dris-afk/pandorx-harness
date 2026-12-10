package artifacts

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStoreListAndReadWorkItems(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)
	ctx := context.Background()

	// 1. Initially empty
	items, err := store.ListWorkItems(ctx)
	if err != nil {
		t.Fatalf("ListWorkItems: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("expected 0 items, got %d", len(items))
	}

	// 2. Add an active item with plan.md and apply.md
	activeDir := filepath.Join(root, ActiveDirName, "task-one")
	if err := os.MkdirAll(activeDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(activeDir, "plan.md"), []byte("# Plan — Task One\nPlan text"), 0o644); err != nil {
		t.Fatalf("write plan: %v", err)
	}
	if err := os.WriteFile(filepath.Join(activeDir, "apply.md"), []byte("# Apply — Task One\nApply text"), 0o644); err != nil {
		t.Fatalf("write apply: %v", err)
	}

	// 3. Add an archived item with plan.md
	archiveDir := filepath.Join(root, ArchiveDirName, "task-old")
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		t.Fatalf("mkdir archive: %v", err)
	}
	if err := os.WriteFile(filepath.Join(archiveDir, "plan.md"), []byte("# Plan — Old\nOld text"), 0o644); err != nil {
		t.Fatalf("write archive plan: %v", err)
	}

	items, err = store.ListWorkItems(ctx)
	if err != nil {
		t.Fatalf("ListWorkItems: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}

	// 4. Read active item
	content, err := store.ReadWorkItem(ctx, "task-one")
	if err != nil {
		t.Fatalf("ReadWorkItem(task-one): %v", err)
	}
	if !strings.Contains(content.Plan, "Plan text") || !strings.Contains(content.Apply, "Apply text") {
		t.Errorf("unexpected content: %+v", content)
	}

	// 5. Read archived item
	oldContent, err := store.ReadWorkItem(ctx, "task-old")
	if err != nil {
		t.Fatalf("ReadWorkItem(task-old): %v", err)
	}
	if !strings.Contains(oldContent.Plan, "Old text") {
		t.Errorf("unexpected old content: %+v", oldContent)
	}

	// 6. Non-existent slug returns error
	_, err = store.ReadWorkItem(ctx, "non-existent")
	if err == nil {
		t.Fatalf("expected error for non-existent item, got nil")
	}

	// 7. Test Shortcut-style Kanban columns
	cardContent := "# Plan — 045 Task\n\nCanonical plan description\n\n## Apply & Execution Evidence\n\nExecuted tests passing\n\n## Review Findings\n\nVerdict: GREEN\n"
	cardPath, err := store.SaveKanbanCard(ctx, PlanColDir, "045-shortcut-flow", cardContent)
	if err != nil {
		t.Fatalf("SaveKanbanCard: %v", err)
	}
	if !strings.Contains(cardPath, filepath.Join(root, PlanColDir, "045-shortcut-flow.md")) {
		t.Errorf("unexpected card path: %s", cardPath)
	}

	// Move to progress
	movedPath, err := store.MoveKanbanCard(ctx, "045-shortcut-flow", PlanColDir, ProgressColDir, "Extra Execution", "More logs")
	if err != nil {
		t.Fatalf("MoveKanbanCard: %v", err)
	}
	if !strings.Contains(movedPath, filepath.Join(root, ProgressColDir, "045-shortcut-flow.md")) {
		t.Errorf("unexpected moved path: %s", movedPath)
	}

	// Verify reading consolidated card
	kanbanContent, err := store.ReadWorkItem(ctx, "045-shortcut-flow")
	if err != nil {
		t.Fatalf("ReadWorkItem(045-shortcut-flow): %v", err)
	}
	if !strings.Contains(kanbanContent.Plan, "Canonical plan description") {
		t.Errorf("expected plan section in kanban card, got: %s", kanbanContent.Plan)
	}
	if !strings.Contains(kanbanContent.Apply, "Executed tests passing") {
		t.Errorf("expected apply section in kanban card, got: %s", kanbanContent.Apply)
	}
	if !strings.Contains(kanbanContent.Review, "Verdict: GREEN") {
		t.Errorf("expected review section in kanban card, got: %s", kanbanContent.Review)
	}
}
