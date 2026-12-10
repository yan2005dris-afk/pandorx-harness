package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// TestTheLineageShowRefusesAnEmptyStepName is the edge probe of the
// `--output` flag: an explicitly passed value must never be silently
// ignored. An empty step name is not a step, so the command must refuse it
// the way it refuses a step that does not exist, instead of printing the
// summary of the lineage and exiting with success.
func TestTheLineageShowRefusesAnEmptyStepName(t *testing.T) {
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

	// The flag was passed explicitly, with an empty value: the command must
	// refuse it, not silently print something else and exit with success.
	if _, err := executeCapability(t, "lineage", "show", "abc123", "--db", db, "--output", ""); err == nil {
		t.Error("an empty --output was ignored: the summary was printed with a success exit")
	}

	// A step that does not exist is refused with the name in the message.
	_, err = executeCapability(t, "lineage", "show", "abc123", "--db", db, "--output", "s_absent")
	if err == nil || !strings.Contains(err.Error(), "s_absent") {
		t.Errorf("the absent step was not refused with its name: %v", err)
	}
}
