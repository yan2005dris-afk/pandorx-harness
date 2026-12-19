package sqlite_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// newBoundedLineageStore opens a lineage database whose payloads are bounded
// by an artifact store next to it, as the workspace composition does.
func newBoundedLineageStore(t *testing.T) (*orchsqlite.LineageStoreSQLite, *platsqlite.DB, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "lineage.db")
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("platsqlite.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store, err := storage.NewArtifactStore(orchsqlite.ContextManifestRoot(dbPath), orchsqlite.LineageArtifactOwner)
	if err != nil {
		t.Fatalf("NewArtifactStore: %v", err)
	}
	return orchsqlite.NewLineageStoreSQLite(db).WithArtifacts(store), db, dbPath
}

// appendLargeStep seals one step whose output is far above the preview bound.
func appendLargeStep(t *testing.T, l *orchestration.Lineage, stepID, output string) *orchestration.StepRecord {
	t.Helper()
	step := &orchestration.StepRecord{
		Schema:     "pandorx.step/v1",
		StepID:     stepID,
		LineageID:  l.ID,
		Sequence:   len(l.StepsList()),
		Kind:       orchestration.StepKindImplementer,
		Provider:   "codex",
		Model:      "test-model",
		StartedAt:  time.Now().UTC(),
		Output:     output,
		PromptHash: "prompt",
	}
	if err := l.AppendStep(step); err != nil {
		t.Fatalf("AppendStep: %v", err)
	}
	return step
}

func TestLineageStoreBoundsLargeOutputsAndResolvesThem(t *testing.T) {
	s, db, _ := newBoundedLineageStore(t)
	ctx := context.Background()
	full := strings.Repeat("the plan line\n", 2000)
	l := orchestration.NewLineage("lin-bounded", "f", "t")
	appendLargeStep(t, l, "s_big", full)
	if err := s.Save(ctx, l); err != nil {
		t.Fatalf("Save: %v", err)
	}

	var stepRaw string
	if err := db.QueryRowContext(ctx, "SELECT payload FROM step_records WHERE step_id = 's_big'").Scan(&stepRaw); err != nil {
		t.Fatalf("query step_records: %v", err)
	}
	var stored orchestration.StepRecord
	if err := json.Unmarshal([]byte(stepRaw), &stored); err != nil {
		t.Fatalf("decode step payload: %v", err)
	}
	if stored.Output == full {
		t.Fatal("the step payload kept the whole output")
	}
	if stored.OutputRef == nil || stored.OutputSummary == nil || !stored.OutputSummary.Truncated {
		t.Fatalf("the step payload does not declare the cut: ref=%v summary=%+v", stored.OutputRef, stored.OutputSummary)
	}
	if stored.OutputSummary.SourceBytes != len(full) || stored.OutputSummary.SourceHash != sdomain.ArtifactHash([]byte(full)) {
		t.Fatalf("summary = %+v, want the identity of the %d-byte source", stored.OutputSummary, len(full))
	}

	var lineageRaw string
	if err := db.QueryRowContext(ctx, "SELECT payload FROM lineages WHERE id = 'lin-bounded'").Scan(&lineageRaw); err != nil {
		t.Fatalf("query lineages: %v", err)
	}
	if len(lineageRaw) >= len(full) {
		t.Fatalf("the lineage payload is %d bytes: it kept the whole output (source %d)", len(lineageRaw), len(full))
	}

	got, err := s.Load(ctx, "lin-bounded")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got == nil || len(got.StepsList()) != 1 {
		t.Fatalf("loaded lineage = %+v", got)
	}
	if got.StepsList()[0].Output != full {
		t.Fatalf("Load returned %d bytes, want the whole %d-byte output", len(got.StepsList()[0].Output), len(full))
	}
	if err := got.StepsList()[0].Verify(); err != nil {
		t.Fatalf("the hydrated step does not verify: %v", err)
	}
}

func TestLineageStoreKeepsInlineOutputOfLegacyRows(t *testing.T) {
	s, db, _ := newBoundedLineageStore(t)
	ctx := context.Background()
	full := strings.Repeat("legacy output\n", 500)
	l := orchestration.NewLineage("lin-legacy", "f", "t")
	appendLargeStep(t, l, "s_legacy", full)
	// A row written before payload bounding existed: no store, no reference.
	if err := orchsqlite.NewLineageStoreSQLite(db).Save(ctx, l); err != nil {
		t.Fatalf("Save: %v", err)
	}
	// The same row read with a store configured is still the whole legacy output.
	got, err := s.Load(ctx, "lin-legacy")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	step := got.StepsList()[0]
	if !step.OutputIsLegacy() {
		t.Fatalf("a step without reference or summary must read as legacy: ref=%v summary=%+v", step.OutputRef, step.OutputSummary)
	}
	if step.Output != full {
		t.Fatalf("legacy output = %d bytes, want the whole %d", len(step.Output), len(full))
	}
}

func TestLineageStoreBoundsTheReviewBaseline(t *testing.T) {
	s, db, _ := newBoundedLineageStore(t)
	ctx := context.Background()
	baseline := strings.Repeat("file.go|12|345\n", 1000)
	l := orchestration.NewLineage("lin-baseline", "f", "t")
	step := &orchestration.StepRecord{
		Schema: "pandorx.step/v1", StepID: "s_review", LineageID: l.ID,
		Kind: orchestration.StepKindImplementer, Provider: "codex", Model: "m",
		StartedAt: time.Now().UTC(), Output: "done", PromptHash: "prompt",
		ReviewWorkspace: &orchestration.ReviewWorkspace{Baseline: baseline, StateHash: "state"},
	}
	if err := l.AppendStep(step); err != nil {
		t.Fatalf("AppendStep: %v", err)
	}
	if err := s.Save(ctx, l); err != nil {
		t.Fatalf("Save: %v", err)
	}

	var raw string
	if err := db.QueryRowContext(ctx, "SELECT payload FROM step_records WHERE step_id = 's_review'").Scan(&raw); err != nil {
		t.Fatalf("query step_records: %v", err)
	}
	var stored orchestration.StepRecord
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		t.Fatalf("decode step payload: %v", err)
	}
	if stored.ReviewWorkspace == nil || stored.ReviewWorkspace.Baseline != "" || stored.ReviewWorkspace.BaselineRef == nil {
		t.Fatalf("the baseline was not stored by reference: %+v", stored.ReviewWorkspace)
	}

	got, err := s.Load(ctx, "lin-baseline")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if ws := got.StepsList()[0].ReviewWorkspace; ws == nil || ws.Baseline != baseline {
		t.Fatalf("loaded baseline = %d bytes, want the whole %d", len(ws.Baseline), len(baseline))
	}
	if err := got.StepsList()[0].Verify(); err != nil {
		t.Fatalf("the hydrated step does not verify: %v", err)
	}
}

func TestLineageStoreBrokenOutputReferenceIsTyped(t *testing.T) {
	s, _, dbPath := newBoundedLineageStore(t)
	ctx := context.Background()
	l := orchestration.NewLineage("lin-broken", "f", "t")
	appendLargeStep(t, l, "s_broken", strings.Repeat("x", 5000))
	if err := s.Save(ctx, l); err != nil {
		t.Fatalf("Save: %v", err)
	}

	stored, err := s.Load(ctx, "lin-broken")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	ref := stored.StepsList()[0].OutputRef
	if ref == nil {
		t.Fatal("the stored step has no output reference")
	}
	store, err := storage.NewArtifactStore(orchsqlite.ContextManifestRoot(dbPath), orchsqlite.LineageArtifactOwner)
	if err != nil {
		t.Fatalf("NewArtifactStore: %v", err)
	}
	path, err := store.Path(*ref)
	if err != nil {
		t.Fatalf("Path: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatalf("remove stored object: %v", err)
	}

	_, err = s.Load(ctx, "lin-broken")
	if !errors.Is(err, sdomain.ErrArtifactNotFound) {
		t.Fatalf("Load error = %v, want ErrArtifactNotFound", err)
	}
}
