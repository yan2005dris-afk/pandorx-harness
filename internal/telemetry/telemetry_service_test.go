package telemetry

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

// saveLineage persists the lineage row and its sealed steps directly: the
// telemetry package is a leaf and must not depend on the runner store.
func saveLineage(t *testing.T, db *sqlite.DB, lin *orchestration.Lineage) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO lineages (id, flow_name, task, state, status, created_at, payload)
VALUES (?, ?, ?, ?, ?, ?, '{}')`, lin.ID, lin.FlowName, lin.Task, string(lin.State), string(lin.Status), time.Now().UTC()); err != nil {
		t.Fatalf("insert lineage: %v", err)
	}
	for _, step := range lin.Steps {
		payload, err := json.Marshal(step)
		if err != nil {
			t.Fatalf("marshal step: %v", err)
		}
		if _, err := db.Exec(`INSERT INTO step_records (step_id, lineage_id, sequence, kind, lens, provider, model, identity, started_at, sealed_at, payload)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, step.StepID, step.LineageID, step.Sequence, step.Kind, step.Lens, step.Provider, step.Model, step.Identity, step.StartedAt, step.SealedAt, string(payload)); err != nil {
			t.Fatalf("insert step %s: %v", step.StepID, err)
		}
	}
}

func TestTelemetryQueryReport(t *testing.T) {
	dir := t.TempDir()
	db, err := sqlite.Open(filepath.Join(dir, "pandorx.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	lin := orchestration.NewLineage("lin-tel-1", "test-flow", "telemetry test task")
	lin.RegisterLenses([]orchestration.Lens{orchestration.LensSpecsContract})
	s1 := &orchestration.StepRecord{
		Schema:       orchestration.SchemaStepRecord,
		StepID:       "s_1",
		ParentStepID: "",
		LineageID:    lin.ID,
		Sequence:     0,
		Kind:         orchestration.StepKindPlanner,
		Provider:     "claude",
		Model:        "claude-3-7-sonnet",
		TokensIn:     1000,
		TokensOut:    200,
		CostUSD:      0.005,
		StartedAt:    time.Now().UTC(),
	}
	s1.Seal()
	if err := lin.AppendStep(s1); err != nil {
		t.Fatalf("append s1: %v", err)
	}

	s2 := &orchestration.StepRecord{
		Schema:       orchestration.SchemaStepRecord,
		StepID:       "s_2",
		ParentStepID: "s_1",
		LineageID:    lin.ID,
		Sequence:     1,
		Kind:         orchestration.StepKindImplementer,
		Provider:     "opencode",
		Model:        "big-pickle",
		TokensIn:     1500,
		TokensOut:    400,
		CostUSD:      0.002,
		StartedAt:    time.Now().UTC(),
	}
	s2.Seal()
	if err := lin.AppendStep(s2); err != nil {
		t.Fatalf("append s2: %v", err)
	}

	s3 := &orchestration.StepRecord{
		Schema:       orchestration.SchemaStepRecord,
		StepID:       "s_3",
		ParentStepID: "s_2",
		LineageID:    lin.ID,
		Sequence:     2,
		Kind:         orchestration.StepKindLens,
		Lens:         orchestration.LensSpecsContract,
		Provider:     "claude",
		Model:        "haiku",
		TokensIn:     800,
		TokensOut:    150,
		CostUSD:      0.001,
		StartedAt:    time.Now().UTC(),
	}
	s3.Seal()
	if err := lin.AppendStep(s3); err != nil {
		t.Fatalf("append s3: %v", err)
	}

	measured, unmeasured := true, false
	s4 := &orchestration.StepRecord{
		Schema: orchestration.SchemaStepRecord, StepID: "s_4", ParentStepID: "s_3",
		LineageID: lin.ID, Sequence: 3, Kind: orchestration.StepKindImplementer,
		Provider: "antigravity", Model: "gemini", TokensInMeasured: &measured,
		TokensOutMeasured: &measured, CostMeasured: &unmeasured, StartedAt: time.Now().UTC(),
	}
	s4.Seal()
	if err := lin.AppendStep(s4); err != nil {
		t.Fatalf("append s4: %v", err)
	}

	saveLineage(t, db, lin)

	svc := NewTelemetryService(db)
	report, err := svc.QueryReport(context.Background(), "lin-tel-1")
	if err != nil {
		t.Fatalf("QueryReport: %v", err)
	}

	if report.Total.TokensIn != 3300 {
		t.Errorf("Total.TokensIn = %d, want 3300", report.Total.TokensIn)
	}
	if report.Total.TokensOut != 750 {
		t.Errorf("Total.TokensOut = %d, want 750", report.Total.TokensOut)
	}
	if report.Total.TotalTokens != 4050 {
		t.Errorf("Total.TotalTokens = %d, want 4050", report.Total.TotalTokens)
	}
	if report.Total.Count != 4 {
		t.Errorf("Total.Count = %d, want 4", report.Total.Count)
	}
	if report.Total.TokensInMeasuredCount != 4 || report.Total.TokensOutMeasuredCount != 4 || report.Total.CostMeasuredCount != 3 {
		t.Errorf("measurement counts = %+v, want token counts 4/4 and cost count 3", report.Total)
	}

	// By provider
	claudeAgg := report.ByProvider["claude"]
	if claudeAgg.TokensIn != 1800 || claudeAgg.TokensOut != 350 || claudeAgg.Count != 2 {
		t.Errorf("claudeAgg = %+v, want in=1800 out=350 count=2", claudeAgg)
	}

	opencodeAgg := report.ByProvider["opencode"]
	if opencodeAgg.TokensIn != 1500 || opencodeAgg.TokensOut != 400 || opencodeAgg.Count != 1 {
		t.Errorf("opencodeAgg = %+v, want in=1500 out=400 count=1", opencodeAgg)
	}

	// By lens
	lensAgg := report.ByLens[string(orchestration.LensSpecsContract)]
	if lensAgg.TokensIn != 800 || lensAgg.TokensOut != 150 {
		t.Errorf("lensAgg = %+v, want in=800 out=150", lensAgg)
	}

	// Formatted output
	text := FormatPlainText(report)
	if text == "" || len(text) < 50 {
		t.Errorf("FormatPlainText output seems too short: %q", text)
	}
}

func TestTelemetryQueryReportCountsUndecodablePayloads(t *testing.T) {
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "pandorx.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	// The lineage row is a foreign key target of step_records.
	lin := orchestration.NewLineage("lin-bad", "flow", "task")
	saveLineage(t, db, lin)
	if _, err := db.Exec(`INSERT INTO step_records (step_id, lineage_id, sequence, kind, lens, provider, model, identity, started_at, sealed_at, payload)
VALUES ('bad', 'lin-bad', 0, 'implementer', '', 'claude', 'm', 'id', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', 'not-json')`); err != nil {
		t.Fatalf("insert corrupt row: %v", err)
	}

	report, err := NewTelemetryService(db).QueryReport(context.Background(), "lin-bad")
	if err != nil {
		t.Fatalf("QueryReport: %v", err)
	}
	if report.Skipped != 1 || report.Total.Count != 0 {
		t.Fatalf("Skipped=%d Count=%d, want 1 and 0", report.Skipped, report.Total.Count)
	}
	if out := FormatPlainText(report); !strings.Contains(out, "WARNING: 1 step record") {
		t.Errorf("plain text must warn about skipped records, got:\n%s", out)
	}
}

func TestAddUsageExcludesUnmeasuredValuesAndCountsKnownMeasurements(t *testing.T) {
	measured, absent := true, false
	var got Aggregation
	addUsage(&got, 0, 5, 0, &measured, &measured, &absent)
	addUsage(&got, 8, 0, 0.25, &absent, &measured, &measured)
	if got.TokensIn != 0 || got.TokensOut != 5 || got.TotalTokens != 5 || got.CostUSD != 0.25 {
		t.Fatalf("aggregation = %+v", got)
	}
	if got.TokensInMeasuredCount != 1 || got.TokensOutMeasuredCount != 2 || got.CostMeasuredCount != 1 {
		t.Fatalf("measurement counts = %+v", got)
	}
	if got.Count != 2 {
		t.Fatalf("Count = %d, want 2", got.Count)
	}
	var measuredZero Aggregation
	addUsage(&measuredZero, 0, 0, 0, &measured, &measured, &measured)
	text := FormatPlainText(&TelemetryReport{Total: measuredZero})
	if !strings.Contains(text, "Total Tokens In:  0 (1 measured)") || !strings.Contains(text, "Total Cost (USD): $0.000000 (1 measured)") {
		t.Fatalf("plain-text report hides measured zero: %q", text)
	}
}

func TestAddUsageTreatsLegacyZeroAsUnknownButKeepsLegacyNonZero(t *testing.T) {
	var got Aggregation
	addUsage(&got, 0, 0, 0, nil, nil, nil)
	addUsage(&got, 6, 2, 0.125, nil, nil, nil)
	if got.TokensIn != 6 || got.TokensOut != 2 || got.TotalTokens != 8 || got.CostUSD != 0.125 {
		t.Fatalf("legacy aggregate = %+v", got)
	}
	if got.TokensInMeasuredCount != 1 || got.TokensOutMeasuredCount != 1 || got.CostMeasuredCount != 1 {
		t.Fatalf("legacy measurement counts = %+v", got)
	}
}

func TestTelemetryReportOrchestratorField(t *testing.T) {
	dir := t.TempDir()
	db, err := sqlite.Open(filepath.Join(dir, "pandorx.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	lin := orchestration.NewLineage("lin-orch-cost", "test-flow", "orchestrator cost test")
	lin.RegisterLenses([]orchestration.Lens{orchestration.LensSpecsContract})

	// Orchestrator step
	s1 := &orchestration.StepRecord{
		Schema:    orchestration.SchemaStepRecord,
		StepID:    "s_1",
		LineageID: lin.ID,
		Sequence:  0,
		Kind:      orchestration.StepKindOrchestrator,
		Provider:  "claude",
		Model:     "claude-3-7-sonnet",
		TokensIn:  500,
		TokensOut: 200,
		CostUSD:   0.01,
		StartedAt: time.Now().UTC(),
	}
	s1.Seal()
	if err := lin.AppendStep(s1); err != nil {
		t.Fatalf("append s1: %v", err)
	}

	// Implementer step (should NOT go into Orchestrator field)
	s2 := &orchestration.StepRecord{
		Schema:       orchestration.SchemaStepRecord,
		StepID:       "s_2",
		ParentStepID: "s_1",
		LineageID:    lin.ID,
		Sequence:     1,
		Kind:         orchestration.StepKindImplementer,
		Provider:     "opencode",
		Model:        "gpt-4",
		TokensIn:     1000,
		TokensOut:    500,
		CostUSD:      0.02,
		StartedAt:    time.Now().UTC(),
	}
	s2.Seal()
	if err := lin.AppendStep(s2); err != nil {
		t.Fatalf("append s2: %v", err)
	}

	saveLineage(t, db, lin)

	svc := NewTelemetryService(db)
	report, err := svc.QueryReport(context.Background(), "lin-orch-cost")
	if err != nil {
		t.Fatalf("QueryReport: %v", err)
	}

	// Orchestrator field should only have the orchestrator step's data
	if report.Orchestrator.TokensIn != 500 {
		t.Errorf("Orchestrator.TokensIn = %d, want 500", report.Orchestrator.TokensIn)
	}
	if report.Orchestrator.TokensOut != 200 {
		t.Errorf("Orchestrator.TokensOut = %d, want 200", report.Orchestrator.TokensOut)
	}
	if report.Orchestrator.CostUSD != 0.01 {
		t.Errorf("Orchestrator.CostUSD = %f, want 0.01", report.Orchestrator.CostUSD)
	}
	if report.Orchestrator.Count != 1 {
		t.Errorf("Orchestrator.Count = %d, want 1", report.Orchestrator.Count)
	}

	// Total should include both steps
	if report.Total.TokensIn != 1500 {
		t.Errorf("Total.TokensIn = %d, want 1500", report.Total.TokensIn)
	}

	// FormatPlainText should include orchestrator breakdown
	text := FormatPlainText(report)
	if !strings.Contains(text, "Orchestrator Cost Breakdown") {
		t.Errorf("FormatPlainText should include orchestrator breakdown, got:\n%s", text)
	}
	if !strings.Contains(text, "Tokens In:  500") {
		t.Errorf("FormatPlainText should show orchestrator tokens in, got:\n%s", text)
	}
}

func TestTelemetryReportNoOrchestratorField(t *testing.T) {
	// When there are no orchestrator steps, the Orchestrator field should be empty
	dir := t.TempDir()
	db, err := sqlite.Open(filepath.Join(dir, "pandorx.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	lin := orchestration.NewLineage("lin-no-orch", "test-flow", "no orchestrator")
	lin.RegisterLenses([]orchestration.Lens{orchestration.LensSpecsContract})

	s1 := &orchestration.StepRecord{
		Schema:    orchestration.SchemaStepRecord,
		StepID:    "s_1",
		LineageID: lin.ID,
		Sequence:  0,
		Kind:      orchestration.StepKindImplementer,
		Provider:  "claude",
		Model:     "claude-3-7-sonnet",
		TokensIn:  100,
		TokensOut: 50,
		CostUSD:   0.005,
		StartedAt: time.Now().UTC(),
	}
	s1.Seal()
	if err := lin.AppendStep(s1); err != nil {
		t.Fatalf("append s1: %v", err)
	}

	saveLineage(t, db, lin)

	svc := NewTelemetryService(db)
	report, err := svc.QueryReport(context.Background(), "lin-no-orch")
	if err != nil {
		t.Fatalf("QueryReport: %v", err)
	}

	if report.Orchestrator.Count != 0 {
		t.Errorf("Orchestrator.Count = %d, want 0 (no orchestrator steps)", report.Orchestrator.Count)
	}

	// FormatPlainText should NOT include orchestrator breakdown
	text := FormatPlainText(report)
	if strings.Contains(text, "Orchestrator Cost Breakdown") {
		t.Errorf("FormatPlainText should NOT include orchestrator breakdown when there are no orchestrator steps, got:\n%s", text)
	}
}
