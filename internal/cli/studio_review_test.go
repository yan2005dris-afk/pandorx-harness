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
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	"github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/state"
)

// TestReviewJobOverIPC is WU4: a review decision goes through the governed use
// case, a stale revision never decides and a repeated command is idempotent.
func TestReviewJobOverIPC(t *testing.T) {
	workspace, dbPath := reviewTestWorkspace(t)
	seedReviewCheckpoint(t, dbPath, "review-job", "lin-review", 1)
	call := reviewBrokerConn(t, workspace, dbPath, "review-job")

	stale := call("review-stale", "jobs/review", "review", map[string]any{
		"job_id": "review-job", "decision": "approve", "expected_review_revision": 99,
	})
	if code, details := brokerError(t, stale); code != "stale_version" || details["current"] != float64(1) || details["expected"] != float64(99) {
		t.Fatalf("stale review = %v, %v; want stale_version with expected 99 and current 1", code, details)
	}
	if code, _ := brokerError(t, call("review-invalid", "jobs/review", "review", map[string]any{"job_id": "review-job"})); code != "invalid_params" {
		t.Fatalf("invalid review code = %v, want invalid_params", code)
	}

	decided := call("review-1", "jobs/review", "review", map[string]any{
		"job_id": "review-job", "decision": "reject", "command_id": "cmd-review",
	})
	result, ok := decided["result"].(map[string]any)
	if !ok || result["schema"] != "pandorx.studio.review_decision_result/v1" || result["accepted"] != true {
		t.Fatalf("jobs/review = %v, want the accepted result", decided)
	}
	transition, _ := result["transition"].(map[string]any)
	if transition["confirmed"] != true || transition["lineage_state"] != "invalidated" || transition["job_state"] != "done" || transition["approval_id"] == "" {
		t.Fatalf("review transition = %v, want the confirmed rejection", transition)
	}

	repeated := call("review-2", "jobs/review", "review", map[string]any{
		"job_id": "review-job", "decision": "reject", "command_id": "cmd-review",
	})
	if replayed, _ := repeated["result"].(map[string]any); replayed["accepted"] != true ||
		replayed["transition"].(map[string]any)["approval_id"] != transition["approval_id"] {
		t.Fatalf("repeated review = %v, want the stored approval %v", repeated, transition["approval_id"])
	}

	if code, _ := brokerError(t, call("review-3", "jobs/review", "review", map[string]any{
		"job_id": "review-job", "decision": "reject", "command_id": "cmd-other",
	})); code != "duplicate_command" {
		t.Fatalf("second review command = %v, want duplicate_command", code)
	}

	t.Setenv("PANDORX_DELEGATED_ROLE", "implementer")
	if code, _ := brokerError(t, call("review-delegated", "jobs/review", "review", map[string]any{
		"job_id": "review-job", "decision": "approve",
	})); code != "unauthorized" {
		t.Fatalf("delegated review = %v, want unauthorized", code)
	}
}

// TestReviewJobKeepsAcceptanceApartFromTransition is S7: an already applied
// decision over a lineage still awaiting review is accepted, not confirmed.
func TestReviewJobKeepsAcceptanceApartFromTransition(t *testing.T) {
	workspace, dbPath := reviewTestWorkspace(t)
	seedReviewCheckpoint(t, dbPath, "review-pending", "lin-pending", 1)
	approval := seedAppliedReviewApproval(t, dbPath, "lin-pending", "cmd-applied")
	call := reviewBrokerConn(t, workspace, dbPath, "review-pending")

	response := call("review-pending-1", "jobs/review", "review", map[string]any{
		"job_id": "review-pending", "decision": "approve", "command_id": "cmd-applied",
	})
	result, ok := response["result"].(map[string]any)
	if !ok || result["accepted"] != true {
		t.Fatalf("jobs/review = %v, want it accepted", response)
	}
	transition, _ := result["transition"].(map[string]any)
	if transition["confirmed"] != false || transition["lineage_state"] != "awaiting_review_approval" || transition["approval_id"] != approval.ID {
		t.Fatalf("transition = %v, want accepted without confirmation", transition)
	}
}

// reviewTestWorkspace prepares the catalog and the policy the use case resolves.
func reviewTestWorkspace(t *testing.T) (workspace, dbPath string) {
	t.Helper()
	globalHome(t)
	workspace, dbPath = t.TempDir(), filepath.Join(t.TempDir(), "workspace.db")
	t.Setenv("PANDORX_DELEGATED_ROLE", "")
	delegateTestCatalog(t)
	if _, err := executeCapability(t, "delegation", "allow", "--global", "--reason", "the test authorizes it"); err != nil {
		t.Fatalf("allow delegation: %v", err)
	}
	t.Setenv("PANDORX_NO_AUTOSTART", "1")
	return workspace, dbPath
}

// reviewBrokerConn serves the broker, subscribes to jobID and returns the
// request helper.
func reviewBrokerConn(t *testing.T, workspace, dbPath, jobID string) func(id, method, kind string, extra map[string]any) map[string]any {
	t.Helper()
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
		select {
		case <-brokerDone:
		case <-time.After(10 * time.Second):
		}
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
		select {
		case err := <-brokerDone:
			t.Fatalf("broker did not listen on %s: %v (diag: %s)", socketPath, err, diag.String())
		default:
			t.Fatalf("broker did not listen on %s (diag: %s)", socketPath, diag.String())
		}
	}
	t.Cleanup(func() { _ = conn.Close() })
	reader := json.NewDecoder(conn)
	send := func(id, method, kind string, extra map[string]any) map[string]any {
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
		for {
			var msg map[string]any
			if err := reader.Decode(&msg); err != nil {
				t.Fatalf("read response %s: %v (diag: %s)", id, err, diag.String())
			}
			// The event poll of the subscription can deliver jobs/event
			// notifications between requests: skip them until the response
			// of this request arrives.
			if msg["id"] != id {
				continue
			}
			return msg
		}
	}
	if accepted := send("sub-"+jobID, "jobs/subscribe", "subscribe", map[string]any{"job_id": jobID, "after_cursor": 0}); accepted["result"] == nil {
		t.Fatalf("subscribe to %s = %v", jobID, accepted)
	}
	return send
}

// brokerError extracts the stable application code and its details.
func brokerError(t *testing.T, response map[string]any) (any, map[string]any) {
	t.Helper()
	failure, _ := response["error"].(map[string]any)
	data, _ := failure["data"].(map[string]any)
	body, _ := data["error"].(map[string]any)
	details, _ := body["details"].(map[string]any)
	return body["code"], details
}

// seedReviewCheckpoint enqueues a Job paused at the review checkpoint of a
// lineage with one sealed implementer step.
func seedReviewCheckpoint(t *testing.T, dbPath, jobID, lineageID string, reviewRevision int) {
	t.Helper()
	db, err := sqlite.Open(dbPath, sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ctx := context.Background()
	repo := jobs.NewDelegateJobRepositorySQLite(db.DB)
	requireApproval := true
	job := &jobs.DelegateJob{ID: jobID, Role: "implementer", Provider: "mock", Model: "a-model",
		Task: "review the work", State: string(jobs.DelegateJobQueued), RequireReviewApproval: &requireApproval}
	if err := repo.Enqueue(ctx, job); err != nil {
		t.Fatalf("enqueue %s: %v", jobID, err)
	}
	claimed, err := repo.Claim(ctx, "review-test-worker", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("claim %s = %+v, %v", jobID, claimed, err)
	}
	if err := repo.PauseAwaitingReview(ctx, leaseOf(claimed), lineageID, "s_impl", "the diff"); err != nil {
		t.Fatalf("pause %s: %v", jobID, err)
	}
	ln := lineage.NewLineage(lineageID, "delegate:implementer", "review the work")
	ln.ReviewJobID, ln.ReviewRevision = jobID, reviewRevision
	step := &lineage.StepRecord{Schema: lineage.SchemaStepRecord, StepID: "s_impl", LineageID: lineageID, Sequence: 0,
		Kind: lineage.StepKindImplementer, Provider: "mock", Model: "a-model", Output: "the diff"}
	if err := ln.AppendStep(step); err != nil {
		t.Fatalf("append step: %v", err)
	}
	ln.State = state.StateAwaitingReviewApproval
	if err := runner.NewLineageStoreSQLite(db).Save(ctx, ln); err != nil {
		t.Fatalf("save lineage: %v", err)
	}
}

// seedAppliedReviewApproval records the durable decision of a crashed review.
func seedAppliedReviewApproval(t *testing.T, dbPath, lineageID, key string) pdd.Approval {
	t.Helper()
	db, err := sqlite.Open(dbPath, sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ledger := pdd.NewApprovalStoreSQLite(db)
	claimed, ok, err := ledger.Claim(context.Background(), pdd.ApprovalRequest{
		Proposal: pdd.ProposalRef{LineageID: lineageID, Kind: pdd.ProposalKindReview, Revision: 1},
		Decision: pdd.DecisionApprove, IdempotencyKey: key,
	})
	if err != nil || !ok {
		t.Fatalf("claim approval = %t, %v", ok, err)
	}
	applied, err := ledger.MarkApplied(context.Background(), claimed.ID, 0)
	if err != nil {
		t.Fatalf("apply approval: %v", err)
	}
	return applied
}
