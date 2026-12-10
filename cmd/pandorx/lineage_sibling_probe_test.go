package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
)

func TestTheLineageShowRefusesAnEmptyStoreAndKeepsTheSummary(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "p.db")
	sink, err := orchsqlite.Open(db)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	lineage := orchdomain.NewLineage("abc123", "flow", "task")
	step := &orchdomain.StepRecord{
		Schema: orchdomain.SchemaStepRecord, StepID: "s_1", LineageID: lineage.ID,
		Sequence: 0, Kind: orchdomain.StepKindImplementer, Provider: "mock",
		Model: "a-model", Output: "the plan of the work",
	}
	if err := lineage.AppendStep(step); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := sink.Save(context.Background(), lineage); err != nil {
		t.Fatalf("save: %v", err)
	}
	sink.Close()

	out, err := executeCapability(t, "lineage", "show", "abc123", "--db", "")
	if err == nil || !strings.Contains(err.Error(), "storage: path is required") {
		t.Errorf("an empty --db was not refused: %v", err)
	}
	if strings.Contains(out, "id: abc123") {
		t.Errorf("the summary was printed with an empty --db: %s", out)
	}
	out, err = executeCapability(t, "lineage", "show", "abc123", "--db", db)
	if err != nil {
		t.Fatalf("the summary was refused: %v", err)
	}
	if !strings.Contains(out, "id: abc123") || !strings.Contains(out, "steps: 1") {
		t.Errorf("the summary was not printed: %s", out)
	}
}
