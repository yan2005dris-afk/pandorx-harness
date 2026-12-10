package cli

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// writeLegacyLineageForTheBudgetProbe writes a lineage of the shape that
// existed before the correction budget: the record carries no
// "correction_budget_lines" key at all. The steps are the sealed ones of a
// real run, so the record is indistinguishable from one that a version of
// pandorx without the budget wrote.
func writeLegacyLineageForTheBudgetProbe(t *testing.T, path string) string {
	t.Helper()
	sink, err := orchsqlite.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sink.Close()

	lineage := orchestration.NewLineage("legacybudgetlineage", "mock-flow", "a task")
	stepID, err := orchestration.NewStepID()
	if err != nil {
		t.Fatalf("new step id: %v", err)
	}
	record := orchestration.StepRecord{
		Schema: orchestration.SchemaStepRecord, StepID: stepID, LineageID: lineage.ID,
		Sequence: 0, Kind: orchestration.StepKindOrchestrator, Provider: "mock",
		Model: "none", PromptHash: "prompt", OutputHash: "output", Output: "the plan",
	}
	record.Seal()
	if err := lineage.AppendStep(&record); err != nil {
		t.Fatalf("append the step: %v", err)
	}

	payload, err := json.Marshal(lineage)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(payload, &raw); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	delete(raw, "correction_budget_lines")
	legacy, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal the legacy lineage: %v", err)
	}

	_, err = sink.DB().ExecContext(context.Background(), `
INSERT INTO lineages (id, flow_name, task, state, status, created_at, payload)
VALUES (?, ?, ?, ?, ?, ?, ?);`,
		lineage.ID, lineage.FlowName, lineage.Task, string(lineage.State), string(lineage.Status), time.Now().UTC(), string(legacy),
	)
	if err != nil {
		t.Fatalf("write the legacy lineage: %v", err)
	}
	return lineage.ID
}

// TestTheProbeALineageRecordedBeforeTheBudgetStillLoadsAndVerifies covers the
// storage compatibility of the change: a lineage recorded before the budget
// existed must still load, must still carry no cap, and its sealed steps
// must still verify.
func TestTheProbeALineageRecordedBeforeTheBudgetStillLoadsAndVerifies(t *testing.T) {
	path := t.TempDir() + "/pandorx.db"
	id := writeLegacyLineageForTheBudgetProbe(t, path)

	sink, err := orchsqlite.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sink.Close()

	lineage, err := sink.Load(context.Background(), id)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if lineage == nil {
		t.Fatal("the legacy lineage did not load")
	}
	if lineage.CorrectionBudgetLines != 0 {
		t.Errorf("the legacy lineage carries the cap %d, want none", lineage.CorrectionBudgetLines)
	}
	steps := lineage.StepsList()
	if len(steps) != 1 {
		t.Fatalf("the lineage holds %d steps, want one", len(steps))
	}
	if err := steps[0].Verify(); err != nil {
		t.Errorf("the sealed step does not verify: %v", err)
	}
}

// TestTheProbeTheCapOfALineageSurvivesTheStore covers the persistence of the
// cap: a lineage that declares one keeps it across the store.
func TestTheProbeTheCapOfALineageSurvivesTheStore(t *testing.T) {
	path := t.TempDir() + "/pandorx.db"
	sink, err := orchsqlite.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sink.Close()

	lineage := orchestration.NewLineage("cappedlineage", "mock-flow", "a task")
	lineage.CorrectionBudgetLines = 42
	if err := sink.Save(context.Background(), lineage); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded, err := sink.Load(context.Background(), lineage.ID)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if loaded.CorrectionBudgetLines != 42 {
		t.Errorf("the lineage carries the cap %d, want 42", loaded.CorrectionBudgetLines)
	}
}
