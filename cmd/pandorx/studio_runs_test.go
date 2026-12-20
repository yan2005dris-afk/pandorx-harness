//go:build linux || darwin

package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	pddsqlite "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// TestStudioRunPhaseDecisions pins the phase table: every board column maps to
// one existing role, a human stage stops, and an unknown column fails closed.
func TestStudioRunPhaseDecisions(t *testing.T) {
	for _, test := range []struct {
		status board.TaskStatus
		role   string
	}{
		{board.TaskStatusPlan, "orchestrator"},
		{board.TaskStatusProgress, "implementer"},
		{board.TaskStatusReview, "reviewer"},
	} {
		role, err := studioRunDecisionFor(test.status)
		if err != nil || role != test.role {
			t.Fatalf("decision for %q = %q, %v; want %q", test.status, role, err, test.role)
		}
	}
	if _, err := studioRunDecisionFor(board.TaskStatusDone); !errors.Is(err, errHumanApprovalRequired) {
		t.Fatalf("decision for done = %v, want the human approval stop", err)
	}
	if _, err := studioRunDecisionFor(board.TaskStatus("archived")); !errors.Is(err, errUnmappedPhase) {
		t.Fatalf("decision for an unknown column = %v, want errUnmappedPhase", err)
	}
}

// TestStudioRunPhaseTableIsData proves the open/closed shape: a new board
// column is a new table entry, and the lookup logic does not change.
func TestStudioRunPhaseTableIsData(t *testing.T) {
	extended := make(map[board.TaskStatus]studioRunDecision, len(studioRunPhases)+2)
	for status, decision := range studioRunPhases {
		extended[status] = decision
	}
	// A new work column reuses an existing role.
	extended[board.TaskStatus("QA")] = studioRunDecision{Role: "reviewer"}
	if decision, err := lookupStudioRunDecision(extended, "QA"); err != nil || decision.Role != "reviewer" {
		t.Fatalf("QA decision = %+v, %v; want the reviewer role", decision, err)
	}
	// A human-only column is a stop, not a new role.
	extended[board.TaskStatus("blocked")] = studioRunDecision{Stop: errHumanApprovalRequired}
	if decision, err := lookupStudioRunDecision(extended, "blocked"); err != nil || !errors.Is(decision.Stop, errHumanApprovalRequired) {
		t.Fatalf("blocked decision = %+v, %v; want the human stop", decision, err)
	}
	// A column nobody mapped still fails closed.
	if _, err := lookupStudioRunDecision(extended, "archived"); !errors.Is(err, errUnmappedPhase) {
		t.Fatalf("unmapped column = %v, want errUnmappedPhase", err)
	}
}

// TestRunsAuthorizeOverIPC is WU3: the broker derives the execution role from
// the board phase, authorizes and dispatches through the existing delegation
// use case, replays idempotently, and never starts a run for a done task, an
// unmapped task or a delegated role.
func TestRunsAuthorizeOverIPC(t *testing.T) {
	globalHome(t)
	workspace := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	store := pddsqlite.NewBoardStoreSQLite(db)
	ctx := context.Background()
	for _, task := range []board.Task{
		{Slug: "plan-flow", Title: "Planear", Status: board.TaskStatusPlan, PlanMarkdown: "# Plan"},
		{Slug: "progress-flow", Title: "Implementar", Status: board.TaskStatusProgress, PlanMarkdown: "# Plan"},
		{Slug: "review-flow", Title: "Revisar", Status: board.TaskStatusReview, PlanMarkdown: "# Plan"},
		{Slug: "done-flow", Title: "Terminada", Status: board.TaskStatusDone, PlanMarkdown: "# Plan"},
		{Slug: "replay-flow", Title: "Repetir", Status: board.TaskStatusProgress, PlanMarkdown: "# Plan"},
	} {
		if _, err := store.UpsertTask(ctx, task); err != nil {
			_ = db.Close()
			t.Fatalf("seed %s: %v", task.Slug, err)
		}
	}
	// The delegate resolver accepts any column from a living document, so the
	// review phase is exercised as the real PDD flow writes it.
	reviewDoc := filepath.Join(workspace, "pdd", "review", "review-flow.md")
	if err := os.MkdirAll(filepath.Dir(reviewDoc), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(reviewDoc, []byte("# Plan: Revisar\n\nStatus: review\nRevision: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// plan and review phases need an applied approval at the frozen revision;
	// progress uses the legacy window and done never reaches authorization.
	ledger := pddsqlite.NewApprovalStoreSQLite(db)
	for _, slug := range []string{"plan-flow", "review-flow"} {
		claimed, ok, err := ledger.Claim(ctx, pdddomain.ApprovalRequest{
			Proposal: pdddomain.ProposalRef{LineageID: "lin_" + slug, Kind: pdddomain.ProposalKindPlan, Revision: 1},
			TaskSlug: slug, Decision: pdddomain.DecisionApprove, IdempotencyKey: "approval-" + slug,
		})
		if err != nil || !ok {
			_ = db.Close()
			t.Fatalf("claim approval of %s = %t, %v", slug, ok, err)
		}
		if _, err := ledger.MarkApplied(ctx, claimed.ID, 1); err != nil {
			_ = db.Close()
			t.Fatalf("apply approval of %s: %v", slug, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PANDORX_DELEGATED_ROLE", "")
	delegateTestCatalog(t)
	if _, err := executeCapability(t, "delegation", "allow", "--global", "--reason", "the test authorizes it"); err != nil {
		t.Fatalf("allow delegation: %v", err)
	}
	t.Setenv("PANDORX_NO_AUTOSTART", "1")

	socketPath := startJobUnixBrokerForTest(t, workspace, dbPath, defaultJobUnixBrokerLimits)
	conn := dialJobUnixBrokerForTest(t, socketPath)
	defer func() { _ = conn.Close() }()
	reader := json.NewDecoder(conn)
	call := func(id, method, kind string, extra map[string]any) map[string]any {
		t.Helper()
		params := map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": kind, "request_id": id}
		for key, value := range extra {
			params[key] = value
		}
		writeJobUnixBrokerRequest(t, conn, id, method, params)
		return readJobUnixBrokerMessage(t, conn, reader)
	}
	errorCode := func(response map[string]any) any {
		t.Helper()
		failure, _ := response["error"].(map[string]any)
		data, _ := failure["data"].(map[string]any)
		body, _ := data["error"].(map[string]any)
		return body["code"]
	}

	for _, test := range []struct {
		slug string
		role string
	}{
		{"plan-flow", "orchestrator"},
		{"progress-flow", "implementer"},
		{"review-flow", "reviewer"},
	} {
		response := call("authorize-"+test.slug, "runs/authorize", "runs_authorize", map[string]any{"task_slug": test.slug})
		authorized, ok := response["result"].(map[string]any)
		if !ok || authorized["schema"] != "pandorx.studio.run/v1" {
			t.Fatalf("%s runs/authorize = %v, want the A46 run", test.slug, response)
		}
		runID, _ := authorized["id"].(string)
		if got := runJobRole(t, dbPath, runID); got != test.role {
			t.Fatalf("%s ran as %q, want %q", test.slug, got, test.role)
		}
	}

	if got := errorCode(call("authorize-done", "runs/authorize", "runs_authorize", map[string]any{"task_slug": "done-flow"})); got != "human_approval_required" {
		t.Fatalf("done runs/authorize error = %v, want human_approval_required", got)
	}
	if got := errorCode(call("authorize-missing", "runs/authorize", "runs_authorize", map[string]any{"task_slug": "nope"})); got != "task_not_found" {
		t.Fatalf("unknown task error = %v, want task_not_found", got)
	}
	if got := errorCode(call("authorize-empty", "runs/authorize", "runs_authorize", nil)); got != "invalid_params" {
		t.Fatalf("missing task error = %v, want invalid_params", got)
	}

	first, ok := call("authorize-replay-1", "runs/authorize", "runs_authorize", map[string]any{"task_slug": "replay-flow", "command_id": "cmd-1"})["result"].(map[string]any)
	if !ok {
		t.Fatal("first replay authorization returned no run")
	}
	replay, ok := call("authorize-replay-2", "runs/authorize", "runs_authorize", map[string]any{"task_slug": "replay-flow", "command_id": "cmd-1"})["result"].(map[string]any)
	if !ok || replay["id"] != first["id"] {
		t.Fatalf("replayed runs/authorize = %v, want run %v", replay, first["id"])
	}

	t.Setenv("PANDORX_DELEGATED_ROLE", "implementer")
	if got := errorCode(call("authorize-delegated", "runs/authorize", "runs_authorize", map[string]any{"task_slug": "replay-flow"})); got != "unauthorized" {
		t.Fatalf("delegated runs/authorize error = %v, want unauthorized", got)
	}
}

// runJobRole reads the role of the Job a run dispatched: the A46 run does not
// expose it, and the role is what the phase derivation decides.
func runJobRole(t *testing.T, dbPath, runID string) string {
	t.Helper()
	db, err := platsqlite.OpenReadOnly(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	run, err := projectsqlite.NewExecutionRunRepositorySQLite(db.DB).Get(context.Background(), runID)
	if err != nil {
		t.Fatalf("read run %s: %v", runID, err)
	}
	job, err := projectsqlite.NewDelegateJobRepositorySQLite(db.DB).Get(context.Background(), run.References.JobID)
	if err != nil {
		t.Fatalf("read job %s of run %s: %v", run.References.JobID, runID, err)
	}
	return job.Role
}
