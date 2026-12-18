package sqlite_test

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func openChildDecisionTestRepo(t *testing.T) (*platsqlite.DB, *projectsqlite.DelegateJobRepositorySQLite) {
	t.Helper()
	db, err := platsqlite.Open(filepath.Join(t.TempDir(), "child-decisions.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
}

func createChildInputCheckpoint(t *testing.T, repo *projectsqlite.DelegateJobRepositorySQLite, id string) *project.DelegateJob {
	t.Helper()
	ctx := t.Context()
	if err := repo.Enqueue(ctx, &project.DelegateJob{
		ID: id, Role: "orchestrator", Phase: "execution", Provider: "mock", Model: "test", Task: "parent task",
	}); err != nil {
		t.Fatalf("enqueue parent: %v", err)
	}
	claimed, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatalf("claim parent: %v", err)
	}
	if err := repo.PauseNeedsInput(ctx, leaseOf(claimed), childProposalQuestion("first"), "parent-lineage", "step-first"); err != nil {
		t.Fatalf("pause parent: %v", err)
	}
	parent, err := repo.Get(ctx, id)
	if err != nil {
		t.Fatalf("get paused parent: %v", err)
	}
	if parent.State != string(project.DelegateJobNeedsInput) {
		t.Fatalf("parent state = %q, want needs_input", parent.State)
	}
	if _, _, err := parent.ChildProposal(); err != nil {
		t.Fatalf("parse child proposal: %v", err)
	}
	return parent
}

func childProposalQuestion(ticket string) string {
	return project.ChildDelegationPrefix + `{"mode":"native","units":[{"role":"implementer","ticket":"` + ticket + `"}]}`
}

func TestDecideChildBatchBindsCurrentProposalAndChecksDecision(t *testing.T) {
	db, repo := openChildDecisionTestRepo(t)
	parent := createChildInputCheckpoint(t, repo, "child-decision-current")
	_, batch, err := parent.ChildProposal()
	if err != nil {
		t.Fatalf("get child batch: %v", err)
	}
	if err := repo.CheckChildBatchDecision(t.Context(), batch, "approve"); err == nil {
		t.Fatal("check succeeded before a decision was recorded")
	}
	if err := repo.DecideChildBatch(t.Context(), parent, batch, "approve"); err != nil {
		t.Fatalf("record current proposal decision: %v", err)
	}

	var parentID, stepID, decision string
	if err := db.DB.QueryRowContext(t.Context(), `SELECT parent_job_id, parent_step_id, decision
		FROM delegation_child_decisions WHERE batch_id = ?`, batch).Scan(&parentID, &stepID, &decision); err != nil {
		t.Fatalf("read child decision: %v", err)
	}
	if parentID != parent.ID || stepID != parent.StepID || decision != "approve" {
		t.Fatalf("stored child decision = (%q, %q, %q), want (%q, %q, approve)", parentID, stepID, decision, parent.ID, parent.StepID)
	}
	if err := repo.CheckChildBatchDecision(t.Context(), batch, "approve"); err != nil {
		t.Fatalf("check matching decision: %v", err)
	}
	for _, tc := range []struct {
		batch    string
		decision string
	}{
		{batch: "missing-batch", decision: "approve"},
		{batch: batch, decision: "reject"},
	} {
		if err := repo.CheckChildBatchDecision(t.Context(), tc.batch, tc.decision); err == nil {
			t.Errorf("CheckChildBatchDecision(%q, %q) succeeded; want rejection", tc.batch, tc.decision)
		}
	}
	if err := repo.DecideChildBatch(t.Context(), parent, batch, "reject"); err == nil {
		t.Fatal("conflicting decision for an existing batch succeeded")
	}
}

func TestDecideChildBatchRejectsObsoleteProposal(t *testing.T) {
	db, repo := openChildDecisionTestRepo(t)
	parent := createChildInputCheckpoint(t, repo, "child-decision-obsolete")
	_, batch, err := parent.ChildProposal()
	if err != nil {
		t.Fatalf("get child batch: %v", err)
	}
	if _, err := db.DB.ExecContext(t.Context(), `UPDATE delegation_jobs SET step_id = ?, question = ? WHERE id = ?`,
		"step-current", childProposalQuestion("second"), parent.ID); err != nil {
		t.Fatalf("replace current proposal: %v", err)
	}

	if err := repo.DecideChildBatch(t.Context(), parent, batch, "approve"); err == nil {
		t.Fatal("decision for an obsolete proposal succeeded")
	}
	var decisions int
	if err := db.DB.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM delegation_child_decisions WHERE batch_id = ?`, batch).Scan(&decisions); err != nil {
		t.Fatalf("count obsolete decisions: %v", err)
	}
	if decisions != 0 {
		t.Fatalf("obsolete proposal recorded %d decisions, want 0", decisions)
	}
}

func TestResumeChildCheckpointRequeuesMatchingProposalAndAppendsEvent(t *testing.T) {
	_, repo := openChildDecisionTestRepo(t)
	parent := createChildInputCheckpoint(t, repo, "child-checkpoint-resume")
	_, batch, err := parent.ChildProposal()
	if err != nil {
		t.Fatalf("get child batch: %v", err)
	}
	if err := repo.DecideChildBatch(t.Context(), parent, batch, "approve"); err != nil {
		t.Fatalf("record child decision: %v", err)
	}
	if err := repo.CheckChildBatchDecision(t.Context(), batch, "approve"); err != nil {
		t.Fatalf("check child decision: %v", err)
	}

	beforeEvents, err := repo.ListJobEvents(t.Context(), parent.ID, 0, 100)
	if err != nil {
		t.Fatalf("list events before resume: %v", err)
	}
	const answer = "child result"
	if err := repo.ResumeChildCheckpoint(t.Context(), parent, answer); err != nil {
		t.Fatalf("resume matching checkpoint: %v", err)
	}
	after, err := repo.Get(t.Context(), parent.ID)
	if err != nil {
		t.Fatalf("get resumed parent: %v", err)
	}
	if after.State != string(project.DelegateJobQueued) || after.UserAnswer != answer || after.QueuedAt.IsZero() {
		t.Fatalf("resumed parent = %+v, want queued with answer and queued_at", after)
	}
	if after.ClaimedBy != "" || !after.LeaseExpiresAt.IsZero() {
		t.Fatalf("resumed parent retained lease fields: %+v", after)
	}
	afterEvents, err := repo.ListJobEvents(t.Context(), parent.ID, 0, 100)
	if err != nil {
		t.Fatalf("list events after resume: %v", err)
	}
	if len(afterEvents) != len(beforeEvents)+1 {
		t.Fatalf("event count after resume = %d, before = %d; want one durable event", len(afterEvents), len(beforeEvents))
	}
	event := afterEvents[len(afterEvents)-1]
	if event.FromState != string(project.DelegateJobNeedsInput) || event.State != string(project.DelegateJobQueued) ||
		event.Actor != project.JobEventActorChildCheckpoint || event.CauseCode != project.JobEventCauseChildCheckpoint {
		t.Fatalf("checkpoint resume event = %+v", event)
	}
}

func TestResumeChildCheckpointRejectsObsoleteProposalWithoutMutation(t *testing.T) {
	db, repo := openChildDecisionTestRepo(t)
	parent := createChildInputCheckpoint(t, repo, "child-checkpoint-obsolete")
	if _, err := db.DB.ExecContext(t.Context(), `UPDATE delegation_jobs SET step_id = ?, question = ? WHERE id = ?`,
		"step-current", childProposalQuestion("second"), parent.ID); err != nil {
		t.Fatalf("replace current proposal: %v", err)
	}
	current, err := repo.Get(t.Context(), parent.ID)
	if err != nil {
		t.Fatalf("get current proposal: %v", err)
	}
	_, batch, err := current.ChildProposal()
	if err != nil {
		t.Fatalf("get current child batch: %v", err)
	}
	if err := repo.DecideChildBatch(t.Context(), current, batch, "approve"); err != nil {
		t.Fatalf("record current proposal decision: %v", err)
	}
	before, err := repo.Get(t.Context(), parent.ID)
	if err != nil {
		t.Fatalf("get parent before stale resume: %v", err)
	}
	beforeEvents, err := repo.ListJobEvents(t.Context(), parent.ID, 0, 100)
	if err != nil {
		t.Fatalf("list events before stale resume: %v", err)
	}

	if err := repo.ResumeChildCheckpoint(t.Context(), parent, "stale child result"); err == nil {
		t.Fatal("resume for an obsolete proposal succeeded")
	}
	after, err := repo.Get(t.Context(), parent.ID)
	if err != nil {
		t.Fatalf("get parent after stale resume: %v", err)
	}
	afterEvents, err := repo.ListJobEvents(t.Context(), parent.ID, 0, 100)
	if err != nil {
		t.Fatalf("list events after stale resume: %v", err)
	}
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("stale resume changed parent:\nbefore: %+v\nafter:  %+v", before, after)
	}
	if !reflect.DeepEqual(afterEvents, beforeEvents) {
		t.Fatalf("stale resume changed durable events:\nbefore: %+v\nafter:  %+v", beforeEvents, afterEvents)
	}
}

func TestChildBatchLedgerStoresModeAndSealsResults(t *testing.T) {
	_, repo := openChildDecisionTestRepo(t)
	parent := createChildInputCheckpoint(t, repo, "child-ledger")
	ctx := t.Context()
	_, batch, err := parent.ChildProposal()
	if err != nil {
		t.Fatalf("get child batch: %v", err)
	}
	if err := repo.DecideChildBatch(ctx, parent, batch, "approve"); err != nil {
		t.Fatalf("record native decision: %v", err)
	}
	if ledger, err := repo.GetChildBatch(ctx, batch); err != nil || ledger.Mode != project.ChildBatchModeNative || ledger.Decision != "approve" || ledger.Results != nil {
		t.Fatalf("ledger = %+v, %v; want approve/native without results", ledger, err)
	}
	results := project.ChildBatchResults{
		Schema: project.ChildBatchResultsSchema, Outcome: project.ChildBatchOutcomeCompleted,
		Units: []project.ChildBatchUnit{{Ticket: "first", Role: "implementer", Mode: project.ChildBatchModeNative, AgentID: "agent-1", State: "done"}},
	}
	sealed, err := repo.SealChildBatch(ctx, batch, results)
	if err != nil {
		t.Fatalf("seal child batch: %v", err)
	}
	if again, err := repo.SealChildBatch(ctx, batch, results); err != nil || again != sealed {
		t.Fatalf("repeated seal = %q, %v; want the stored seal", again, err)
	}
	conflicting := results
	conflicting.Outcome = project.ChildBatchOutcomeAbandoned
	if _, err := repo.SealChildBatch(ctx, batch, conflicting); !errors.Is(err, delegate_jobs.ErrChildBatchSealed) {
		t.Fatalf("conflicting seal = %v, want ErrChildBatchSealed", err)
	}
}

func TestResumeChildCheckpointRollsBackWhenEventAppendFails(t *testing.T) {
	db, repo := openChildDecisionTestRepo(t)
	parent := createChildInputCheckpoint(t, repo, "child-checkpoint-event-failure")
	_, batch, err := parent.ChildProposal()
	if err != nil {
		t.Fatalf("get child batch: %v", err)
	}
	if err := repo.DecideChildBatch(t.Context(), parent, batch, "approve"); err != nil {
		t.Fatalf("record child decision: %v", err)
	}
	before, err := repo.Get(t.Context(), parent.ID)
	if err != nil {
		t.Fatalf("get parent before failed resume: %v", err)
	}
	beforeEvents, err := repo.ListJobEvents(t.Context(), parent.ID, 0, 100)
	if err != nil {
		t.Fatalf("list events before failed resume: %v", err)
	}
	if _, err := db.DB.ExecContext(t.Context(), `CREATE TRIGGER reject_child_checkpoint_event
		BEFORE INSERT ON delegation_group_events WHEN NEW.cause_code = 'child_checkpoint'
		BEGIN SELECT RAISE(ABORT, 'injected child checkpoint append failure'); END`); err != nil {
		t.Fatalf("install event failure trigger: %v", err)
	}
	if err := repo.ResumeChildCheckpoint(t.Context(), parent, "child result"); err == nil {
		t.Fatal("resume succeeded despite event append failure")
	}
	after, err := repo.Get(t.Context(), parent.ID)
	if err != nil {
		t.Fatalf("get parent after failed resume: %v", err)
	}
	afterEvents, err := repo.ListJobEvents(t.Context(), parent.ID, 0, 100)
	if err != nil {
		t.Fatalf("list events after failed resume: %v", err)
	}
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("failed resume changed parent:\nbefore: %+v\nafter:  %+v", before, after)
	}
	if !reflect.DeepEqual(afterEvents, beforeEvents) {
		t.Fatalf("failed resume changed durable events:\nbefore: %+v\nafter:  %+v", beforeEvents, afterEvents)
	}
}
