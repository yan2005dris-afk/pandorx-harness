package runner_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/runner"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
	"github.com/yan2005dris-afk/pandorx/internal/state"
)

func TestLineageSearchSource_CollectDocuments(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	sink, err := runner.Open(dbPath)
	if err != nil {
		t.Fatalf("orchsqlite.Open: %v", err)
	}
	defer sink.Close()

	ctx := context.Background()

	l := orchestration.NewLineage("lin-123", "feature-flow", "Add authentication endpoint")
	l.State = state.StatePlanning
	step := &orchestration.StepRecord{
		StepID:    "step-1",
		LineageID: "lin-123",
		Kind:      orchestration.StepKindImplementer,
		Provider:  "claude",
		Model:     "claude-3-5-sonnet",
		Output:    "Implemented JWT authentication and token validation logic.",
		StartedAt: time.Now(),
	}
	if err := l.AppendStep(step); err != nil {
		t.Fatalf("append step: %v", err)
	}

	if err := sink.Save(ctx, l); err != nil {
		t.Fatalf("save lineage: %v", err)
	}

	source := runner.NewLineageSearchSource(sink.DB())
	docs, err := source.CollectDocuments(ctx)
	if err != nil {
		t.Fatalf("collect documents: %v", err)
	}

	if len(docs) != 2 {
		t.Fatalf("expected 2 documents (run + step), got %d", len(docs))
	}

	foundRun := false
	foundStep := false
	for _, doc := range docs {
		if doc.ID == "lin-123" && doc.Category == "run" && doc.Source == "lineage" {
			foundRun = true
		}
		if doc.ID == "lin-123/step-1" && doc.Category == "step" && doc.Source == "lineage" {
			foundStep = true
		}
	}

	if !foundRun {
		t.Errorf("expected to find run doc lin-123")
	}
	if !foundStep {
		t.Errorf("expected to find step doc lin-123/step-1")
	}

	matching, err := source.CollectSearchCandidates(ctx, "JWT", 10)
	if err != nil {
		t.Fatalf("collect query-aware lineage candidates: %v", err)
	}
	if len(matching) != 1 || matching[0].ID != "lin-123/step-1" {
		t.Fatalf("query-aware candidates = %+v, want only matching step", matching)
	}
}

func TestLineageSearchSourceBoundsCandidatesAndUsesStableOrder(t *testing.T) {
	sink, err := runner.Open(filepath.Join(t.TempDir(), "pandorx.db"))
	if err != nil {
		t.Fatalf("orchsqlite.Open: %v", err)
	}
	defer sink.Close()
	ctx := context.Background()
	store := runner.NewLineageStoreSQLite(sink.DB())
	for i := 0; i < 60; i++ {
		lineage := orchestration.NewLineage(fmt.Sprintf("lin-%02d", i), "bounded-flow", fmt.Sprintf("bounded task %02d", i))
		lineage.StartedAt = time.Unix(int64(i), 0).UTC()
		if err := store.Save(ctx, lineage); err != nil {
			t.Fatalf("save lineage %d: %v", i, err)
		}
	}
	got, err := runner.NewLineageSearchSource(sink.DB()).CollectSearchCandidates(ctx, "bounded", 7)
	if err != nil {
		t.Fatalf("CollectSearchCandidates: %v", err)
	}
	if len(got) != 7 {
		t.Fatalf("lineage candidates = %d, want bounded limit 7", len(got))
	}
	if got[0].ID != "lin-59" {
		t.Fatalf("first lineage = %q, want newest lineage lin-59", got[0].ID)
	}
}
