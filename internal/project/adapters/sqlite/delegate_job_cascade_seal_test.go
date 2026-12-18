package sqlite_test

import (
	"context"
	"errors"
	"testing"
	"time"

	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func insertChildDecisionMode(t *testing.T, db *platsqlite.DB, batch, parentID string, mode project.ChildBatchMode) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), `
		INSERT INTO delegation_child_decisions(batch_id, parent_job_id, parent_step_id, decision, mode, decided_at)
		VALUES (?, ?, ?, 'approve', ?, ?)`, batch, parentID, "step-"+batch, string(mode), time.Now().UTC()); err != nil {
		t.Fatalf("insert child decision %s: %v", batch, err)
	}
}

func sealByBatch(t *testing.T, seals []delegate_jobs.CascadeBatchSeal, batch string) delegate_jobs.CascadeBatchSeal {
	t.Helper()
	for _, seal := range seals {
		if seal.BatchID == batch {
			return seal
		}
	}
	t.Fatalf("batch %s missing from %+v", batch, seals)
	return delegate_jobs.CascadeBatchSeal{}
}

// TestCascadeSealsExternalAndNativeBatches covers both ledger outcomes at two
// depths and the fail-closed policy: the seal is written once, a late dispatch
// into the sealed batch is refused, and a different seal never replaces it.
func TestCascadeSealsExternalAndNativeBatches(t *testing.T) {
	db, repo := newCancellationRepo(t)
	ctx := context.Background()
	enqueueGroupJob(t, repo, "seal-ext", "ext-1")
	enqueueGroupJob(t, repo, "seal-ext-2", "ext-2")
	enqueueJob(t, repo, "seal-root")
	insertChildDecisionMode(t, db, "seal-ext", "seal-root", project.ChildBatchModePandorx)
	insertChildDecisionMode(t, db, "seal-ext-2", "ext-1", project.ChildBatchModePandorx)
	insertChildDecisionMode(t, db, "seal-native", "seal-root", project.ChildBatchModeNative)

	result, err := repo.RequestCascadeCancellation(ctx, "seal-root", "")
	if err != nil {
		t.Fatalf("cascade: %v", err)
	}
	ext := sealByBatch(t, result.Batches, "seal-ext")
	if !ext.Sealed || ext.Mode != project.ChildBatchModePandorx || ext.Outcome != project.ChildBatchOutcomeCancelled || ext.Units != 1 {
		t.Fatalf("external seal = %+v", ext)
	}
	if nested := sealByBatch(t, result.Batches, "seal-ext-2"); !nested.Sealed || nested.Outcome != project.ChildBatchOutcomeCancelled || nested.Units != 1 {
		t.Fatalf("second-depth seal = %+v", nested)
	}
	native := sealByBatch(t, result.Batches, "seal-native")
	if !native.Sealed || native.Mode != project.ChildBatchModeNative || native.Outcome != project.ChildBatchOutcomeHostOwned || native.Units != 0 {
		t.Fatalf("native seal = %+v", native)
	}
	external, err := repo.GetChildBatch(ctx, "seal-ext")
	if err != nil || external.Results == nil || external.Results.Outcome != project.ChildBatchOutcomeCancelled ||
		len(external.Results.Units) != 1 || external.Results.Units[0].JobID != "ext-1" || external.Results.Units[0].State != "cancelled" {
		t.Fatalf("external ledger = %+v, %v", external, err)
	}
	nativeLedger, err := repo.GetChildBatch(ctx, "seal-native")
	if err != nil || nativeLedger.Results == nil || nativeLedger.Results.Outcome != project.ChildBatchOutcomeHostOwned || len(nativeLedger.Results.Units) != 0 {
		t.Fatalf("native ledger invented units = %+v, %v", nativeLedger, err)
	}

	repeated, err := repo.RequestCascadeCancellation(ctx, "seal-root", "")
	if err != nil || len(repeated.Batches) != 0 {
		t.Fatalf("repeat sealed again: %+v, %v", repeated, err)
	}
	if _, err := repo.SealChildBatch(ctx, "seal-ext", project.ChildBatchResults{
		Schema: project.ChildBatchResultsSchema, Outcome: project.ChildBatchOutcomeAbandoned, Units: []project.ChildBatchUnit{},
	}); !errors.Is(err, delegate_jobs.ErrChildBatchSealed) {
		t.Fatalf("conflicting seal error = %v, want ErrChildBatchSealed", err)
	}
	if err := repo.Enqueue(ctx, &project.DelegateJob{
		ID: "late-1", GroupID: "seal-ext", Role: "implementer", Provider: "mock", Model: "m", TicketID: "late-1", Task: "late",
	}); !errors.Is(err, delegate_jobs.ErrChildBatchSealed) {
		t.Fatalf("late dispatch error = %v, want ErrChildBatchSealed", err)
	}
	if jobs, err := repo.ListGroup(ctx, "seal-ext"); err != nil || len(jobs) != 1 {
		t.Fatalf("late dispatch created an orphan: %d jobs, %v", len(jobs), err)
	}
	if root, err := repo.Get(ctx, "seal-root"); err != nil {
		t.Fatal(err)
	} else if err := repo.ResumeChildCheckpoint(ctx, root, "late resume"); err == nil {
		t.Fatal("a late resume overwrote the cancelled parent")
	}
}

// TestCascadeKeepsBatchOpenUntilChildrenAreTerminal proves the seal does not
// invent a final state: a running child only reaches cancelling, so the batch
// stays open until its stop is confirmed, and a repeat then seals it.
func TestCascadeKeepsBatchOpenUntilChildrenAreTerminal(t *testing.T) {
	db, repo := newCancellationRepo(t)
	ctx := context.Background()
	enqueueGroupJob(t, repo, "pending-batch", "pending-child")
	enqueueJob(t, repo, "pending-root")
	insertChildDecision(t, db, "pending-batch", "pending-root")
	claimed, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil || claimed == nil || claimed.ID != "pending-child" {
		t.Fatalf("claim running child = %+v, %v", claimed, err)
	}

	result, err := repo.RequestCascadeCancellation(ctx, "pending-root", "")
	if err != nil {
		t.Fatalf("cascade: %v", err)
	}
	seal := sealByBatch(t, result.Batches, "pending-batch")
	if seal.Sealed || len(seal.Pending) != 1 || seal.Pending[0] != "pending-child=cancelling" {
		t.Fatalf("seal with a cancelling child = %+v", seal)
	}
	if ledger, err := repo.GetChildBatch(ctx, "pending-batch"); err != nil || ledger.Results != nil {
		t.Fatalf("batch was sealed early: %+v, %v", ledger, err)
	}

	if err := repo.ConfirmCancellation(ctx, leaseOf(claimed), "", "", "stopped", time.Now()); err != nil {
		t.Fatalf("confirm child cancellation: %v", err)
	}
	repeated, err := repo.RequestCascadeCancellation(ctx, "pending-root", "")
	if err != nil {
		t.Fatalf("repeat cascade: %v", err)
	}
	seal = sealByBatch(t, repeated.Batches, "pending-batch")
	if !seal.Sealed || seal.Outcome != project.ChildBatchOutcomeCancelled || seal.Units != 1 {
		t.Fatalf("seal after confirmation = %+v", seal)
	}
}

// TestCascadeSealsEachParentBatchWithSingleWorkerSlot covers the liveness case:
// two paused parents hold no slot, both children run one at a time, and each
// cascade seals only its own batch.
func TestCascadeSealsEachParentBatchWithSingleWorkerSlot(t *testing.T) {
	db, repo := newCancellationRepo(t)
	ctx := context.Background()
	for _, id := range []string{"parent-a", "parent-b"} {
		enqueueJob(t, repo, id)
		claimed, err := repo.Claim(ctx, "single-slot", time.Minute)
		if err != nil || claimed == nil || claimed.ID != id {
			t.Fatalf("claim %s = %+v, %v", id, claimed, err)
		}
		if err := repo.PauseNeedsInput(ctx, leaseOf(claimed), "question-"+id, "lineage-"+id, "step-"+id); err != nil {
			t.Fatalf("pause %s: %v", id, err)
		}
	}
	if claimed, err := repo.Claim(ctx, "single-slot", time.Minute); claimed != nil || !errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
		t.Fatalf("paused parents held the slot: %+v, %v", claimed, err)
	}
	enqueueGroupJob(t, repo, "batch-a", "child-a")
	enqueueGroupJob(t, repo, "batch-b", "child-b")
	for _, id := range []string{"child-a", "child-b"} {
		claimed, err := repo.Claim(ctx, "single-slot", time.Minute)
		if err != nil || claimed == nil || claimed.ID != id {
			t.Fatalf("claim %s = %+v, %v", id, claimed, err)
		}
		if err := repo.Complete(ctx, leaseOf(claimed), "lineage-"+id, "step-"+id, "ok", time.Now().UTC()); err != nil {
			t.Fatalf("complete %s: %v", id, err)
		}
	}
	insertChildDecision(t, db, "batch-a", "parent-a")
	insertChildDecision(t, db, "batch-b", "parent-b")

	resultA, err := repo.RequestCascadeCancellation(ctx, "parent-a", "")
	if err != nil {
		t.Fatalf("cascade a: %v", err)
	}
	if len(resultA.Batches) != 1 || resultA.Batches[0].BatchID != "batch-a" {
		t.Fatalf("cascade a sealed %+v", resultA.Batches)
	}
	if ledger, err := repo.GetChildBatch(ctx, "batch-b"); err != nil || ledger.Results != nil {
		t.Fatalf("cascade a touched batch b: %+v, %v", ledger, err)
	}
	resultB, err := repo.RequestCascadeCancellation(ctx, "parent-b", "")
	if err != nil || len(resultB.Batches) != 1 || resultB.Batches[0].BatchID != "batch-b" {
		t.Fatalf("cascade b = %+v, %v", resultB, err)
	}
}
