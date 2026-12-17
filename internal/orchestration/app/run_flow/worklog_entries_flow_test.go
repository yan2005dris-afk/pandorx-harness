package run_flow_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	projectorchestrator "github.com/yan2005dris-afk/pandorx/internal/project/adapters/orchestrator"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// rawWorkPayload reads the stored v1 payload of one work-log entry, so a test
// can prove the append-only log was not rewritten.
func rawWorkPayload(t *testing.T, db *platsqlite.DB, id string) string {
	t.Helper()
	var payload string
	if err := db.QueryRow("SELECT payload FROM project_work_log WHERE id = ?;", id).Scan(&payload); err != nil {
		t.Fatalf("read payload of %q: %v", id, err)
	}
	return payload
}

// TestRunAppendsValidWorkLogEntriesAndKeepsTheOldOnes pins A34.4 end to end
// against a temporary SQLite database: the task and cost entries the run used
// to lose are persisted with contract values, and an entry written before the
// run is byte-identical afterwards.
func TestRunAppendsValidWorkLogEntriesAndKeepsTheOldOnes(t *testing.T) {
	ctx := context.Background()
	db, err := platsqlite.Open(filepath.Join(t.TempDir(), "pandorx.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo := projectsqlite.NewProjectRepositorySQLite(db)

	// An entry that already lives in the log, with a valid v1 payload.
	if _, err := repo.AppendWorkEntry(ctx, &project.WorkLogEntry{
		ID:     "wl_existing",
		Kind:   project.WorkKindTask,
		Title:  "work from a previous session",
		Body:   "this payload must not be rewritten",
		Status: project.WorkStatusOpen,
	}); err != nil {
		t.Fatalf("seed work log: %v", err)
	}
	before := rawWorkPayload(t, db, "wl_existing")

	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	pA := &scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10, TokensIn: 120, TokensOut: 30, CostUSD: 0.0042},
	}}
	pB := &scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nthe code", DurationMs: 10},
	}}
	empty := run_flow.ProviderResponse{Output: "lens output", DurationMs: 10}
	pC := &scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{empty, empty, empty, empty}}

	svc := run_flow.NewService().WithWorkLogRecorder(projectorchestrator.NewWorkRecorder(repo))
	res, err := svc.Run(ctx, run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{pA, pB, pC}, Sink: newMemorySink(),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal = %q, want approved", res.TerminalState)
	}

	entries, err := repo.LatestWorkEntries(ctx, "", 0)
	if err != nil {
		t.Fatalf("read work log: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("work-log entries = %d, want 3 (existing, task, cost): %+v", len(entries), entries)
	}

	var taskEntry, costEntry *project.WorkLogEntry
	for i := range entries {
		entry := &entries[i]
		switch entry.ID {
		case "wl_existing":
			if entry.Title != "work from a previous session" || entry.Body != "this payload must not be rewritten" {
				t.Errorf("existing entry changed: %+v", entry)
			}
		default:
			valid := *entry
			if err := valid.Validate(); err != nil {
				t.Errorf("new entry %q does not satisfy the contract: %v", entry.ID, err)
			}
			if entry.Kind == project.WorkKindTask {
				taskEntry = entry
			}
			if entry.Kind == project.WorkKindNote {
				costEntry = entry
			}
		}
	}
	if taskEntry == nil {
		t.Fatal("the task entry was not persisted")
	}
	if taskEntry.Status != project.WorkStatusDone {
		t.Errorf("task entry status = %q, want done for an approved run", taskEntry.Status)
	}
	if costEntry == nil {
		t.Fatal("the orchestrator cost entry was not persisted")
	}
	if costEntry.Status != project.WorkStatusDone {
		t.Errorf("cost entry status = %q, want done", costEntry.Status)
	}
	for _, want := range []string{"orchestrator_tokens_in=120", "orchestrator_tokens_out=30", "orchestrator_cost_usd=0.004200"} {
		if !strings.Contains(costEntry.Body, want) {
			t.Errorf("cost body = %q, want it to contain %q", costEntry.Body, want)
		}
	}
	if after := rawWorkPayload(t, db, "wl_existing"); after != before {
		t.Errorf("the existing payload was rewritten:\nbefore: %s\nafter:  %s", before, after)
	}
}
