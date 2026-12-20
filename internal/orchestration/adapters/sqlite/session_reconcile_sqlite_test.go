package sqlite_test

import (
	"context"
	"testing"
	"time"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// seedSessionLineage stores one lineage with one step that keeps sessionID,
// leaving it in state.
func seedSessionLineage(t *testing.T, store *orchsqlite.LineageStoreSQLite, id, sessionID string, state sdomain.State) {
	t.Helper()
	l := orchestration.NewLineage(id, "flow", "task")
	step := &orchestration.StepRecord{
		Schema: "pandorx.step/v1", StepID: "s_" + id, LineageID: id, Sequence: 0,
		Kind: orchestration.StepKindPlanner, Provider: "claude", Model: "sonnet",
		StartedAt: time.Now().UTC(), Output: "plan", PromptHash: "h", ProviderSessionID: sessionID,
	}
	if err := l.AppendStep(step); err != nil {
		t.Fatalf("AppendStep(%s): %v", id, err)
	}
	if state != "" {
		if err := l.Transition(state); err != nil {
			t.Fatalf("Transition(%s, %s): %v", id, state, err)
		}
	}
	if err := store.Save(context.Background(), l); err != nil {
		t.Fatalf("Save(%s): %v", id, err)
	}
}

// TestLineageProviderSessionOwners proves the lineage side of reconciliation:
// the handle is reported once with the newest Job and whether every Job is
// terminal, and a tombstoned handle stops being an owner.
func TestLineageProviderSessionOwners(t *testing.T) {
	store, db := newTestLineageStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	seedSessionLineage(t, store, "lin-live", "session-live", sdomain.StateImplementing)
	seedSessionLineage(t, store, "lin-terminal", "session-terminal", sdomain.StateApproved)
	seedSessionLineage(t, store, "lin-nojob", "session-nojob", sdomain.StateImplementing)
	seedSessionLineage(t, store, "lin-failed", "session-failed", sdomain.StateImplementing)

	for seq, job := range []struct{ id, state, lineage string }{
		{"job-live", "running", "lin-live"},
		{"job-failed", "failed", "lin-failed"},
	} {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, state, lineage_id, created_at) VALUES (?, ?, 'implementer', 'p', 'm', 't', ?, ?, ?)`,
			job.id, seq+1, job.state, job.lineage, now); err != nil {
			t.Fatal(err)
		}
	}

	owners, err := store.ListProviderSessionOwners(ctx)
	if err != nil {
		t.Fatal(err)
	}
	type facts struct {
		state       sdomain.State
		jobID       string
		jobState    string
		jobTerminal bool
	}
	byLineage := map[string]facts{}
	for _, owner := range owners {
		byLineage[owner.LineageID] = facts{state: owner.State, jobID: owner.JobID, jobState: owner.JobState, jobTerminal: owner.JobTerminal}
	}
	if got := byLineage["lin-live"]; got.jobID != "job-live" || got.jobState != "running" || got.jobTerminal {
		t.Errorf("lin-live = %+v, want its running job as non-terminal", got)
	}
	if got := byLineage["lin-failed"]; got.jobID != "job-failed" || !got.jobTerminal {
		t.Errorf("lin-failed = %+v, want its failed job as terminal", got)
	}
	if got := byLineage["lin-nojob"]; got.jobID != "" || got.jobTerminal {
		t.Errorf("lin-nojob = %+v, want no job", got)
	}
	closed, err := store.CloseProviderSessions(ctx, "lin-terminal", []string{"session-terminal", "session-terminal"}, orchestration.SessionCloseOrphaned, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(closed) != 1 || closed[0] != "session-terminal" {
		t.Fatalf("CloseProviderSessions() = %v, want the handle closed once", closed)
	}
	again, err := store.CloseProviderSessions(ctx, "lin-terminal", []string{"session-terminal"}, orchestration.SessionCloseOrphaned, now)
	if err != nil || len(again) != 0 {
		t.Fatalf("second CloseProviderSessions() = (%v, %v), want a no-op", again, err)
	}
	l, err := store.Load(ctx, "lin-terminal")
	if err != nil || l == nil {
		t.Fatalf("Load(lin-terminal) = (%v, %v)", l, err)
	}
	if !l.ProviderSessionClosed("session-terminal") {
		t.Error("the closed handle has no tombstone")
	}
	if len(l.Steps) != 1 || l.Steps[0].ProviderSessionID != "session-terminal" {
		t.Error("the sealed step was rewritten by the closure")
	}
}
