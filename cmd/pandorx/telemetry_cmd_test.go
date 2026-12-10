package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/telemetry"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestTelemetryCmd(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}

	linStore := orchsqlite.NewLineageStoreSQLite(db)
	lin := orchestration.NewLineage("lin-cli-test", "flow", "task")
	step := &orchestration.StepRecord{
		Schema:       orchestration.SchemaStepRecord,
		StepID:       "step_01",
		LineageID:    lin.ID,
		ParentStepID: "",
		Sequence:     0,
		Kind:         orchestration.StepKindImplementer,
		Provider:     "opencode",
		Model:        "big-pickle",
		TokensIn:     1200,
		TokensOut:    300,
		CostUSD:      0.0015,
		StartedAt:    time.Now().UTC(),
	}
	step.Seal()
	if err := lin.AppendStep(step); err != nil {
		t.Fatalf("append step: %v", err)
	}
	if err := linStore.Save(context.Background(), lin); err != nil {
		t.Fatalf("save lineage: %v", err)
	}
	db.Close()

	// 1. Test plain text output
	out, err := executeCapability(t, "telemetry", "--db", dbPath)
	if err != nil {
		t.Fatalf("telemetry cmd: %v", err)
	}
	if !strings.Contains(out, "Total Tokens In:  1200") {
		t.Errorf("expected 1200 tokens in, got output:\n%s", out)
	}
	if !strings.Contains(out, "opencode:") {
		t.Errorf("expected opencode provider in output:\n%s", out)
	}

	// 2. Test JSON output
	outJSON, err := executeCapability(t, "telemetry", "lin-cli-test", "--db", dbPath, "--json")
	if err != nil {
		t.Fatalf("telemetry cmd --json: %v", err)
	}
	var rep telemetry.Report
	if err := json.Unmarshal([]byte(outJSON), &rep); err != nil {
		t.Fatalf("unmarshal telemetry report JSON: %v (raw: %s)", err, outJSON)
	}
	if rep.Total.TokensIn != 1200 || rep.Total.TokensOut != 300 {
		t.Errorf("rep.Total = %+v, want in=1200 out=300", rep.Total)
	}
	if rep.LineageID != "lin-cli-test" {
		t.Errorf("rep.LineageID = %q, want lin-cli-test", rep.LineageID)
	}
}
