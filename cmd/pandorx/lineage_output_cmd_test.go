package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
)

// TestTheLineageShowPrintsTheOutputOfAStep covers the way an agent reads the
// output a prompt points at: the prompt carries the reference, and the store
// carries the content.
func TestTheLineageShowPrintsTheOutputOfAStep(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "p.db")

	sink, err := orchsqlite.Open(db)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	lineage := orchdomain.NewLineage("abc123", "flow", "task")
	step := &orchdomain.StepRecord{
		Schema:    orchdomain.SchemaStepRecord,
		StepID:    "s_1",
		LineageID: lineage.ID,
		Sequence:  0,
		Kind:      orchdomain.StepKindImplementer,
		Provider:  "mock",
		Model:     "a-model",
		Output:    "the plan of the work",
	}
	if err := lineage.AppendStep(step); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := sink.Save(context.Background(), lineage); err != nil {
		t.Fatalf("save: %v", err)
	}
	sink.Close()

	out, err := executeCapability(t, "lineage", "show", "abc123", "--db", db, "--output", "s_1")
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	if !strings.Contains(out, "the plan of the work") {
		t.Errorf("the output of the step was not printed: %s", out)
	}

	// The summary is still there when no step is asked for.
	out, err = executeCapability(t, "lineage", "show", "abc123", "--db", db)
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	if !strings.Contains(out, "steps: 1") {
		t.Errorf("the summary of the lineage was not printed: %s", out)
	}

	// A step that does not exist is refused.
	if _, err := executeCapability(t, "lineage", "show", "abc123", "--db", db, "--output", "s_absent"); err == nil {
		t.Error("expected the absent step to be refused")
	}
}
