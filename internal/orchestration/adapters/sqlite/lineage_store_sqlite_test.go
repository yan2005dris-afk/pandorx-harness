package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func newTestLineageStore(t *testing.T) (*orchsqlite.LineageStoreSQLite, *platsqlite.DB) {
	t.Helper()
	dir := t.TempDir()
	db, err := platsqlite.Open(filepath.Join(dir, "lineage.db"))
	if err != nil {
		t.Fatalf("platsqlite.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return orchsqlite.NewLineageStoreSQLite(db), db
}

func TestLineageStoreSaveAndLoadRoundTrip(t *testing.T) {
	s, _ := newTestLineageStore(t)
	ctx := context.Background()
	l := orchestration.NewLineage("lin-1", "test-flow", "test-task")
	step := &orchestration.StepRecord{
		Schema:     "pandorx.step/v1",
		StepID:     "s_1",
		LineageID:  "lin-1",
		Sequence:   0,
		Kind:       orchestration.StepKindPlanner,
		Provider:   "codex",
		Model:      "test-model",
		StartedAt:  time.Now().UTC(),
		Output:     "test plan",
		PromptHash: "hash",
	}
	if err := l.AppendStep(step); err != nil {
		t.Fatalf("AppendStep: %v", err)
	}

	if err := s.Save(ctx, l); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := s.Load(ctx, "lin-1")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got == nil {
		t.Fatal("expected lineage, got nil")
	}
	if got.ID != "lin-1" || got.FlowName != "test-flow" || got.Task != "test-task" {
		t.Fatalf("round trip mismatch: %+v", got)
	}
	if len(got.Steps) != 1 || got.Steps[0].StepID != "s_1" {
		t.Fatalf("steps mismatch: %+v", got.Steps)
	}
}

func TestLineageStoreRelationalStepQuery(t *testing.T) {
	s, db := newTestLineageStore(t)
	ctx := context.Background()
	l := orchestration.NewLineage("lin-rel", "f", "t")
	step := &orchestration.StepRecord{
		Schema:     "pandorx.step/v1",
		StepID:     "s_step1",
		LineageID:  "lin-rel",
		Sequence:   0,
		Kind:       orchestration.StepKindImplementer,
		Provider:   "claude",
		Model:      "claude-3-opus",
		StartedAt:  time.Now().UTC(),
		Output:     "code output",
		PromptHash: "hash",
	}
	if err := l.AppendStep(step); err != nil {
		t.Fatalf("AppendStep: %v", err)
	}
	if err := s.Save(ctx, l); err != nil {
		t.Fatal(err)
	}

	var stepID, provider, model string
	err := db.QueryRowContext(ctx, "SELECT step_id, provider, model FROM step_records WHERE lineage_id = ?;", "lin-rel").Scan(&stepID, &provider, &model)
	if err != nil {
		t.Fatalf("query step_records: %v", err)
	}
	if stepID != "s_step1" || provider != "claude" || model != "claude-3-opus" {
		t.Fatalf("unexpected relational step: %s, %s, %s", stepID, provider, model)
	}
}

func TestLineageStoreOverwriteAndList(t *testing.T) {
	s, _ := newTestLineageStore(t)
	ctx := context.Background()

	for _, id := range []string{"b", "a", "c"} {
		l := orchestration.NewLineage(id, "f", "t")
		if err := s.Save(ctx, l); err != nil {
			t.Fatal(err)
		}
	}

	ids, err := s.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(ids) != 3 {
		t.Fatalf("expected 3 ids, got %d", len(ids))
	}
	if ids[0] != "a" || ids[1] != "b" || ids[2] != "c" {
		t.Fatalf("unexpected list order: %v", ids)
	}

	// Overwrite state
	lA := orchestration.NewLineage("a", "f", "t")
	if err := lA.Transition(sdomain.StateImplementing); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(ctx, lA); err != nil {
		t.Fatal(err)
	}

	gotA, err := s.Load(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if gotA.State != sdomain.StateImplementing {
		t.Fatalf("state = %q, want implementing", gotA.State)
	}
}
