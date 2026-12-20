//go:build linux || darwin

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/ipc"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"github.com/yan2005dris-afk/pandorx/internal/pdd"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

// TestRunsAuthorizeOverIPC is WU3: the broker derives the execution role from
// the board phase, authorizes and dispatches through the existing delegation
// use case, replays idempotently, and never starts a run for a done task, an
// unmapped task or a delegated role.
func TestRunsAuthorizeOverIPC(t *testing.T) {
	globalHome(t)
	workspace := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	db, err := sqlite.Open(dbPath, sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	store := pdd.NewBoardStoreSQLite(db)
	ctx := context.Background()
	for _, task := range []pdd.Task{
		{Slug: "plan-flow", Title: "Planear", Status: pdd.TaskStatusPlan, PlanMarkdown: "# Plan"},
		{Slug: "progress-flow", Title: "Implementar", Status: pdd.TaskStatusProgress, PlanMarkdown: "# Plan"},
		{Slug: "review-flow", Title: "Revisar", Status: pdd.TaskStatusReview, PlanMarkdown: "# Plan"},
		{Slug: "done-flow", Title: "Terminada", Status: pdd.TaskStatusDone, PlanMarkdown: "# Plan"},
		{Slug: "replay-flow", Title: "Repetir", Status: pdd.TaskStatusProgress, PlanMarkdown: "# Plan"},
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
	ledger := pdd.NewApprovalStoreSQLite(db)
	for _, slug := range []string{"plan-flow", "review-flow"} {
		claimed, ok, err := ledger.Claim(ctx, pdd.ApprovalRequest{
			Proposal: pdd.ProposalRef{LineageID: "lin_" + slug, Kind: pdd.ProposalKindPlan, Revision: 1},
			TaskSlug: slug, Decision: pdd.DecisionApprove, IdempotencyKey: "approval-" + slug,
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

	sockDir := filepath.Join(t.TempDir(), "s")
	if err := os.MkdirAll(sockDir, 0o700); err != nil {
		t.Fatal(err)
	}
	socketPath := filepath.Join(sockDir, "b.sock")
	brokerCtx, cancelBroker := context.WithCancel(context.Background())
	var diag bytes.Buffer
	brokerDone := make(chan error, 1)
	go func() {
		brokerDone <- ipc.ServeUnixBroker(brokerCtx, socketPath, workspace, dbPath, &diag)
	}()
	t.Cleanup(func() {
		cancelBroker()
		<-brokerDone
	})

	var conn net.Conn
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var dialErr error
		conn, dialErr = net.DialTimeout("unix", socketPath, 200*time.Millisecond)
		if dialErr == nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if conn == nil {
		t.Fatalf("broker did not listen on %s (diag: %s)", socketPath, diag.String())
	}
	defer func() { _ = conn.Close() }()

	reader := json.NewDecoder(conn)
	call := func(id, method, kind string, extra map[string]any) map[string]any {
		t.Helper()
		params := map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": kind, "request_id": id}
		for key, value := range extra {
			params[key] = value
		}
		frame, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Write(append(frame, '\n')); err != nil {
			t.Fatalf("write request %s: %v", id, err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		var msg map[string]any
		if err := reader.Decode(&msg); err != nil {
			t.Fatalf("read response %s: %v (diag: %s)", id, err, diag.String())
		}
		return msg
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
	db, err := sqlite.OpenReadOnly(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	run, err := jobs.NewExecutionRunRepositorySQLite(db.DB).Get(context.Background(), runID)
	if err != nil {
		t.Fatalf("read run %s: %v", runID, err)
	}
	job, err := jobs.NewDelegateJobRepositorySQLite(db.DB).Get(context.Background(), run.References.JobID)
	if err != nil {
		t.Fatalf("read job %s of run %s: %v", run.References.JobID, runID, err)
	}
	return job.Role
}
