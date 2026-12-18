package sqlite_test

import (
	"context"
	"errors"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func insertChildDecision(t *testing.T, db *platsqlite.DB, batch, parentID string) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), `
		INSERT INTO delegation_child_decisions(batch_id, parent_job_id, parent_step_id, decision, decided_at)
		VALUES (?, ?, 'step', 'approve', ?)`, batch, parentID, time.Now().UTC()); err != nil {
		t.Fatalf("insert child decision %s: %v", batch, err)
	}
}

func cascadeMemberByID(t *testing.T, result delegate_jobs.CascadeCancellation, id string) delegate_jobs.CascadeCancellationMember {
	t.Helper()
	for _, member := range result.Members {
		if member.JobID == id {
			return member
		}
	}
	t.Fatalf("member %s missing from %+v", id, result.Members)
	return delegate_jobs.CascadeCancellationMember{}
}

func cancellationEvent(t *testing.T, repo *projectsqlite.DelegateJobRepositorySQLite, jobID string) project.DelegateJobEvent {
	t.Helper()
	events, err := repo.ListJobEvents(context.Background(), jobID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.CauseCode == project.JobEventCauseCancellationRequested {
			return event
		}
	}
	t.Fatalf("no cancellation event for %s: %+v", jobID, events)
	return project.DelegateJobEvent{}
}

// prepareCascadeTree builds root -> batch-1 -> {c-a -> batch-2 -> c-gc} with
// one member per lifecycle state. Claim is FIFO, so each member that must leave
// queued is enqueued and claimed alone before the next one.
func prepareCascadeTree(t *testing.T, db *platsqlite.DB, repo *projectsqlite.DelegateJobRepositorySQLite) {
	t.Helper()
	ctx := context.Background()
	for _, id := range []string{"c-b", "c-review", "c-done", "c-running"} {
		enqueueGroupJob(t, repo, "batch-1", id)
		claimed, err := repo.Claim(ctx, "worker", time.Minute)
		if err != nil || claimed == nil || claimed.ID != id {
			t.Fatalf("claim %s = %+v, %v", id, claimed, err)
		}
		switch id {
		case "c-b":
			err = repo.PauseNeedsInput(ctx, leaseOf(claimed), "question", "lineage", "step")
		case "c-review":
			err = repo.PauseAwaitingReview(ctx, leaseOf(claimed), "lineage", "step", "output")
		case "c-done":
			err = repo.Complete(ctx, leaseOf(claimed), "lineage", "step", "output", time.Now().UTC())
		case "c-running":
			continue // left running so the cascade only requests the stop
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	enqueueGroupJob(t, repo, "batch-1", "c-a")
	enqueueGroupJob(t, repo, "batch-2", "c-gc")
	enqueueJob(t, repo, "c-root")
	insertChildDecision(t, db, "batch-1", "c-root")
	insertChildDecision(t, db, "batch-2", "c-a")
}

func TestCascadeCancellationTargetFirstCoversTreeAndRecoversOnRepeat(t *testing.T) {
	db, repo := newCancellationRepo(t)
	ctx := context.Background()
	prepareCascadeTree(t, db, repo)

	reason := "human_requested: incident 9"
	result, err := repo.RequestCascadeCancellation(ctx, "c-root", reason)
	if err != nil {
		t.Fatalf("cascade cancellation: %v", err)
	}
	if result.RootID != "c-root" || result.Changed != 6 {
		t.Fatalf("cascade result = %+v, want 6 changed", result)
	}
	// The target is reported first and handled before any descendant.
	if result.Members[0].JobID != "c-root" || result.Members[0].Depth != 0 || result.Members[0].Outcome != delegate_jobs.GroupMemberCancelled {
		t.Fatalf("first member = %+v, want the cancelled root", result.Members[0])
	}
	for id, want := range map[string]struct {
		depth   int
		outcome delegate_jobs.GroupCancellationMemberOutcome
	}{
		"c-a":       {1, delegate_jobs.GroupMemberCancelled},
		"c-b":       {1, delegate_jobs.GroupMemberCancelled},
		"c-review":  {1, delegate_jobs.GroupMemberCancelled},
		"c-done":    {1, delegate_jobs.GroupMemberSkippedTerminal},
		"c-running": {1, delegate_jobs.GroupMemberCancelling},
		"c-gc":      {2, delegate_jobs.GroupMemberCancelled},
	} {
		member := cascadeMemberByID(t, result, id)
		if member.Depth != want.depth || member.Outcome != want.outcome {
			t.Fatalf("member %s = %+v, want depth %d outcome %s", id, member, want.depth, want.outcome)
		}
	}

	// Paused members close explicitly with an audited human event; the target
	// and the queued descendants record the same cause.
	for id, fromState := range map[string]project.DelegateJobState{
		"c-root": project.DelegateJobQueued, "c-a": project.DelegateJobQueued,
		"c-b": project.DelegateJobNeedsInput, "c-review": project.DelegateJobAwaitingReviewApproval,
		"c-gc": project.DelegateJobQueued,
	} {
		stored, err := repo.Get(ctx, id)
		if err != nil || stored.State != string(project.DelegateJobCancelled) || stored.ResultCode != "cancelled" ||
			stored.CancelReason != reason || stored.ClaimedBy != "" || !stored.LeaseExpiresAt.IsZero() {
			t.Fatalf("cancelled member %s = %+v, %v", id, stored, err)
		}
		event := cancellationEvent(t, repo, id)
		if event.FromState != string(fromState) || event.Actor != project.JobEventActorHuman {
			t.Fatalf("member %s event = %+v, want human from %s", id, event, fromState)
		}
	}
	if stored, err := repo.Get(ctx, "c-done"); err != nil || stored.State != string(project.DelegateJobDone) || stored.CancelReason != "" {
		t.Fatalf("terminal member mutated = %+v, %v", stored, err)
	}
	if stored, err := repo.Get(ctx, "c-running"); err != nil || stored.State != string(project.DelegateJobCancelling) || stored.CancelReason != reason {
		t.Fatalf("running member = %+v, %v", stored, err)
	}

	repeated, err := repo.RequestCascadeCancellation(ctx, "c-root", "human_requested: later")
	if err != nil {
		t.Fatalf("repeated cascade: %v", err)
	}
	if repeated.Changed != 0 {
		t.Fatalf("repeated cascade changed %d members: %+v", repeated.Changed, repeated)
	}
	for _, id := range []string{"c-root", "c-a", "c-b"} {
		if stored, err := repo.Get(ctx, id); err != nil || stored.CancelReason != reason {
			t.Fatalf("repeated cascade overwrote %s: %+v, %v", id, stored, err)
		}
		assertCancellationCause(t, repo, id, project.JobEventCauseCancellationRequested, 1)
	}

	// A child dispatched after the first run is picked up by repeating: the
	// cascade leaves a recoverable partial result instead of pretending it was
	// complete.
	enqueueGroupJob(t, repo, "batch-1", "c-late")
	recovered, err := repo.RequestCascadeCancellation(ctx, "c-root", reason)
	if err != nil {
		t.Fatalf("recovering cascade: %v", err)
	}
	if member := cascadeMemberByID(t, recovered, "c-late"); recovered.Changed != 1 || member.Depth != 1 || member.Outcome != delegate_jobs.GroupMemberCancelled {
		t.Fatalf("recovered cascade = %+v, late member %+v", recovered, member)
	}
	if stored, err := repo.Get(ctx, "c-late"); err != nil || stored.State != string(project.DelegateJobCancelled) {
		t.Fatalf("late child = %+v, %v", stored, err)
	}
}

func TestCascadeCancellationFixedPointCoversConcurrentDispatch(t *testing.T) {
	db, repo := newCancellationRepo(t)
	ctx := context.Background()
	enqueueGroupJob(t, repo, "batch-race", "race-a")
	enqueueJob(t, repo, "race-root")
	insertChildDecision(t, db, "batch-race", "race-root")
	// Dispatch a new child in the middle of the cascade: cancelling race-a
	// inserts race-late into the same already-approved batch, exactly like a
	// dispatcher that sealed its decision just before the parent was cancelled.
	if _, err := db.ExecContext(ctx, `
		CREATE TRIGGER dispatch_late_child AFTER UPDATE OF state ON delegation_jobs
		WHEN NEW.id = 'race-a' AND NEW.state = 'cancelled'
		BEGIN
			INSERT INTO delegation_jobs (id, seq, role, provider, model, task, ticket_id, group_id, state, created_at)
			VALUES ('race-late', 99, 'implementer', 'mock', 'm', 'late child', 'race-late', 'batch-race', 'queued', CURRENT_TIMESTAMP);
		END`); err != nil {
		t.Fatal(err)
	}
	result, err := repo.RequestCascadeCancellation(ctx, "race-root", "")
	if err != nil {
		t.Fatalf("cascade cancellation: %v", err)
	}
	if member := cascadeMemberByID(t, result, "race-late"); member.Outcome != delegate_jobs.GroupMemberCancelled || result.Changed != 3 {
		t.Fatalf("late child was not reached by re-enumeration: %+v", result)
	}
	if stored, err := repo.Get(ctx, "race-late"); err != nil || stored.State != string(project.DelegateJobCancelled) {
		t.Fatalf("late child = %+v, %v", stored, err)
	}
	// The seal is a snapshot after the fixed point: the late child is in it,
	// so a dispatch that raced the cascade cannot become an orphan unit.
	ledger, err := repo.GetChildBatch(ctx, "batch-race")
	if err != nil || ledger.Results == nil || ledger.Results.Outcome != project.ChildBatchOutcomeCancelled || len(ledger.Results.Units) != 2 {
		t.Fatalf("sealed race ledger = %+v, %v", ledger, err)
	}
}

func TestCascadeCancellationCutsCycles(t *testing.T) {
	db, repo := newCancellationRepo(t)
	ctx := context.Background()
	// A corrupted relation makes the target its own descendant: the recursive
	// query must terminate and the target must be reported once.
	enqueueGroupJob(t, repo, "batch-cycle", "cycle-root")
	if _, err := db.ExecContext(ctx, `
		INSERT INTO delegation_child_decisions(batch_id, parent_job_id, parent_step_id, decision, decided_at)
		VALUES ('batch-cycle', 'cycle-root', 'step', 'approve', ?)`, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	result, err := repo.RequestCascadeCancellation(ctx, "cycle-root", "")
	if err != nil {
		t.Fatalf("cascade on a cycle: %v", err)
	}
	if len(result.Members) != 1 || result.Members[0].JobID != "cycle-root" {
		t.Fatalf("cycle members = %+v, want only the root", result.Members)
	}

	if _, err := repo.RequestCascadeCancellation(ctx, "missing-root", ""); !errors.Is(err, delegate_jobs.ErrNotFound) {
		t.Fatalf("unknown root error = %v, want ErrNotFound", err)
	}
}
