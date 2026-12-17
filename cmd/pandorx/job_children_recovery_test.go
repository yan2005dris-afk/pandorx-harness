package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func (f *admissionFixture) abandon(t *testing.T) (string, error) {
	t.Helper()
	return executeCapability(t, "job", "children", f.parent.ID, "--abandon", f.batch)
}

func writeChildResults(t *testing.T, payload any) string {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "child-results.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestJobChildrenAbandonsDecisionLeftByFailedDispatch(t *testing.T) {
	f := newAdmissionFixture(t, 1)
	ctx := t.Context()
	// A pre-authorized group makes the restrictive dispatch (WU5) refuse the
	// child after the decision is already durable: the batch is stuck.
	if _, err := f.db.DB.ExecContext(ctx, `INSERT INTO delegation_job_groups(id, authorize_pr_review, created_at) VALUES (?, 1, ?)`, f.batch, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if out, err := f.approve(t); err == nil || !strings.Contains(err.Error(), "PR review authorization") {
			t.Fatalf("approve into an authorized group = %v\n%s", err, out)
		}
	}
	ledger, err := f.repo.GetChildBatch(ctx, f.batch)
	if err != nil || ledger.Decision != "approve" || ledger.Results != nil {
		t.Fatalf("ledger after failed dispatch = %+v, %v", ledger, err)
	}
	var decisions int
	if err := f.db.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM delegation_child_decisions WHERE batch_id = ?`, f.batch).Scan(&decisions); err != nil || decisions != 1 {
		t.Fatalf("repeated approval left %d decisions: %v", decisions, err)
	}
	if out, err := f.abandon(t); err != nil {
		t.Fatalf("abandon: %v\n%s", err, out)
	}
	if ledger, err = f.repo.GetChildBatch(ctx, f.batch); err != nil || ledger.Results == nil || ledger.Results.Outcome != project.ChildBatchOutcomeAbandoned {
		t.Fatalf("abandoned ledger = %+v, %v", ledger, err)
	}
	if parent, err := f.repo.Get(ctx, f.parent.ID); err != nil || parent.State != string(project.DelegateJobQueued) {
		t.Fatalf("parent after abandon = %+v, %v", parent, err)
	}
}

func TestJobChildrenAbandonWaitsForTerminalChildren(t *testing.T) {
	f := newAdmissionFixture(t, 2)
	ctx := t.Context()
	if out, err := f.approve(t); err != nil {
		t.Fatalf("approve: %v\n%s", err, out)
	}
	claimed, err := f.repo.Claim(ctx, "recovery-worker", time.Minute)
	if err != nil || claimed.GroupID != f.batch {
		t.Fatalf("claim one child: %+v, %v", claimed, err)
	}
	if out, err := f.abandon(t); err == nil || !strings.Contains(err.Error(), "non-terminal children") {
		t.Fatalf("abandon with a running child = %v\n%s", err, out)
	}
	if parent, err := f.repo.Get(ctx, f.parent.ID); err != nil || parent.State != string(project.DelegateJobNeedsInput) {
		t.Fatalf("parent left needs_input before the seal: %+v, %v", parent, err)
	}
	if ledger, err := f.repo.GetChildBatch(ctx, f.batch); err != nil || ledger.Results != nil {
		t.Fatalf("partial batch was sealed early: %+v, %v", ledger, err)
	}
	if err := f.repo.ConfirmCancellation(ctx, leaseOf(claimed), "", "", "stopped", time.Now()); err != nil {
		t.Fatal(err)
	}
	if out, err := f.abandon(t); err != nil {
		t.Fatalf("second abandon: %v\n%s", err, out)
	}
	ledger, err := f.repo.GetChildBatch(ctx, f.batch)
	if err != nil || ledger.Results == nil || ledger.Results.Outcome != project.ChildBatchOutcomeAbandoned || len(ledger.Results.Units) != 2 {
		t.Fatalf("sealed ledger = %+v, %v", ledger, err)
	}
	if parent, err := f.repo.Get(ctx, f.parent.ID); err != nil || parent.State != string(project.DelegateJobQueued) {
		t.Fatalf("parent after abandon = %+v, %v", parent, err)
	}
}

func TestJobChildrenNativeReportSealsOrRefuses(t *testing.T) {
	f := newAdmissionFixtureMode(t, 1, "native")
	ctx := t.Context()
	if out, err := f.approve(t); err != nil {
		t.Fatalf("approve native batch: %v\n%s", err, out)
	}
	for name, payload := range map[string]any{
		"unknown ticket": []map[string]string{{"ticket": "other", "id": "agent-1", "state": "done"}},
		"missing id":     []map[string]string{{"ticket": "fixture-1", "state": "done"}},
	} {
		path := writeChildResults(t, payload)
		if out, err := executeCapability(t, "job", "children", f.parent.ID, "--resume", f.batch, "--native-results", path); err == nil {
			t.Fatalf("%s: invalid native report accepted\n%s", name, out)
		}
		if ledger, err := f.repo.GetChildBatch(ctx, f.batch); err != nil || ledger.Results != nil {
			t.Fatalf("%s: invalid report sealed the ledger: %+v, %v", name, ledger, err)
		}
		if parent, err := f.repo.Get(ctx, f.parent.ID); err != nil || parent.State != string(project.DelegateJobNeedsInput) {
			t.Fatalf("%s: invalid report resumed the parent: %+v, %v", name, parent, err)
		}
	}
	path := writeChildResults(t, []map[string]string{{"ticket": "fixture-1", "id": "agent-1", "state": "done", "output": "ok"}})
	if out, err := executeCapability(t, "job", "children", f.parent.ID, "--resume", f.batch, "--native-results", path); err != nil {
		t.Fatalf("valid native report: %v\n%s", err, out)
	}
	ledger, err := f.repo.GetChildBatch(ctx, f.batch)
	if err != nil || ledger.Mode != project.ChildBatchModeNative || ledger.Results == nil ||
		ledger.Results.Outcome != project.ChildBatchOutcomeCompleted || len(ledger.Results.Units) != 1 ||
		ledger.Results.Units[0].AgentID != "agent-1" {
		t.Fatalf("sealed native ledger = %+v, %v", ledger, err)
	}
	if parent, err := f.repo.Get(ctx, f.parent.ID); err != nil || parent.State != string(project.DelegateJobQueued) {
		t.Fatalf("parent after native report = %+v, %v", parent, err)
	}
}

func TestJobChildrenAbandonsNativeBatchWithoutInventingStop(t *testing.T) {
	f := newAdmissionFixtureMode(t, 1, "native")
	ctx := t.Context()
	if out, err := f.approve(t); err != nil {
		t.Fatalf("approve native batch: %v\n%s", err, out)
	}
	if out, err := f.abandon(t); err != nil {
		t.Fatalf("abandon native batch: %v\n%s", err, out)
	}
	ledger, err := f.repo.GetChildBatch(ctx, f.batch)
	if err != nil || ledger.Results == nil || ledger.Results.Outcome != project.ChildBatchOutcomeHostOwned || len(ledger.Results.Units) != 0 {
		t.Fatalf("native abandon invented per-unit state: %+v, %v", ledger, err)
	}
	out, err := executeCapability(t, "job", "children", f.parent.ID, "--status", f.batch)
	if err != nil {
		t.Fatalf("status: %v\n%s", err, out)
	}
	var status map[string]any
	if err := json.Unmarshal([]byte(out), &status); err != nil {
		t.Fatal(err)
	}
	if status["sealed"] != true || status["outcome"] != string(project.ChildBatchOutcomeHostOwned) || status["mode"] != string(project.ChildBatchModeNative) {
		t.Fatalf("native status = %+v", status)
	}
	if out, err := executeCapability(t, "job", "tree", f.parent.ID); err != nil || !strings.Contains(out, "sealed=host_owned") {
		t.Fatalf("tree does not report the host-owned seal: %v\n%s", err, out)
	}
}

func TestJobCancelCascadeSealsExternalBatch(t *testing.T) {
	f := newAdmissionFixture(t, 1)
	if out, err := f.approve(t); err != nil {
		t.Fatalf("approve: %v\n%s", err, out)
	}
	out, err := executeCapability(t, "job", "cancel", f.parent.ID, "--cascade")
	if err != nil {
		t.Fatalf("cascade cancel: %v\n%s", err, out)
	}
	if !strings.Contains(out, "batch="+f.batch+" mode=pandorx sealed=true outcome=cancelled units=1") {
		t.Fatalf("cascade output does not report the external seal:\n%s", out)
	}
	if out, err := executeCapability(t, "job", "tree", f.parent.ID); err != nil || !strings.Contains(out, "sealed=cancelled") {
		t.Fatalf("tree does not report the cascade seal: %v\n%s", err, out)
	}
	out, err = executeCapability(t, "job", "children", f.parent.ID, "--status", f.batch)
	if err != nil {
		t.Fatalf("status: %v\n%s", err, out)
	}
	var status map[string]any
	if err := json.Unmarshal([]byte(out), &status); err != nil {
		t.Fatal(err)
	}
	if status["sealed"] != true || status["outcome"] != string(project.ChildBatchOutcomeCancelled) {
		t.Fatalf("status after cascade = %+v", status)
	}
}

func TestJobCancelCascadeSealsNativeBatchHostOwned(t *testing.T) {
	f := newAdmissionFixtureMode(t, 1, "native")
	if out, err := f.approve(t); err != nil {
		t.Fatalf("approve native batch: %v\n%s", err, out)
	}
	out, err := executeCapability(t, "job", "cancel", f.parent.ID, "--cascade")
	if err != nil {
		t.Fatalf("cascade cancel: %v\n%s", err, out)
	}
	if !strings.Contains(out, "mode=native sealed=true outcome=host_owned units=0 host_owned=true") {
		t.Fatalf("cascade did not report the native units as host owned:\n%s", out)
	}
	if out, err := executeCapability(t, "job", "tree", f.parent.ID); err != nil || !strings.Contains(out, "sealed=host_owned") {
		t.Fatalf("tree does not report the host-owned seal: %v\n%s", err, out)
	}
}

func TestJobChildrenResumesParentFromExistingAbandonSeal(t *testing.T) {
	f := newAdmissionFixture(t, 1)
	ctx := t.Context()
	if out, err := f.approve(t); err != nil {
		t.Fatalf("approve: %v\n%s", err, out)
	}
	if _, err := f.repo.RequestGroupCancellation(ctx, f.batch, "test"); err != nil {
		t.Fatal(err)
	}
	children, err := f.repo.ListGroup(ctx, f.batch)
	if err != nil || len(children) != 1 {
		t.Fatalf("children = %d, %v", len(children), err)
	}
	// Simulate a crash between the seal and the parent resume.
	if _, err := f.repo.SealChildBatch(ctx, f.batch, project.ChildBatchResults{
		Schema: project.ChildBatchResultsSchema, Outcome: project.ChildBatchOutcomeAbandoned,
		Units: []project.ChildBatchUnit{{Ticket: children[0].TicketID, Role: children[0].Role, Mode: project.ChildBatchModePandorx, JobID: children[0].ID, State: children[0].State}},
	}); err != nil {
		t.Fatal(err)
	}
	if out, err := f.abandon(t); err != nil {
		t.Fatalf("recover from the existing seal: %v\n%s", err, out)
	}
	if parent, err := f.repo.Get(ctx, f.parent.ID); err != nil || parent.State != string(project.DelegateJobQueued) {
		t.Fatalf("parent after recovery = %+v, %v", parent, err)
	}
}
