package sqlite_test

import (
	"context"
	"errors"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func insertTreeDecision(t *testing.T, db *platsqlite.DB, batch, parent, mode string) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), `
		INSERT INTO delegation_child_decisions(batch_id, parent_job_id, parent_step_id, decision, mode, decided_at)
		VALUES (?, ?, ?, 'approve', ?, ?)`, batch, parent, "step-"+batch, mode, time.Now().UTC()); err != nil {
		t.Fatalf("insert tree decision %s: %v", batch, err)
	}
}

func sealTreeBatch(t *testing.T, repo *projectsqlite.DelegateJobRepositorySQLite, batch string, outcome project.ChildBatchOutcome, units ...project.ChildBatchUnit) {
	t.Helper()
	if _, err := repo.SealChildBatch(context.Background(), batch, project.ChildBatchResults{
		Schema: project.ChildBatchResultsSchema, Outcome: outcome, Units: units,
	}); err != nil {
		t.Fatalf("seal tree batch %s: %v", batch, err)
	}
}

func TestDelegationTreeReportsHierarchyLedgerAndPerUnitState(t *testing.T) {
	db, repo := openChildDecisionTestRepo(t)
	ctx := context.Background()
	enqueueJob(t, repo, "tree-root")
	enqueueGroupJob(t, repo, "tree-batch-1", "tree-a")
	insertTreeDecision(t, db, "tree-batch-1", "tree-root", "pandorx")
	sealTreeBatch(t, repo, "tree-batch-1", project.ChildBatchOutcomeCompleted,
		project.ChildBatchUnit{Ticket: "fix", Role: "implementer", Mode: project.ChildBatchModePandorx, JobID: "tree-a", State: "done"})
	enqueueGroupJob(t, repo, "tree-batch-2", "tree-b")
	insertTreeDecision(t, db, "tree-batch-2", "tree-a", "native")
	sealTreeBatch(t, repo, "tree-batch-2", project.ChildBatchOutcomeHostOwned,
		project.ChildBatchUnit{Ticket: "host", Role: "implementer", Mode: project.ChildBatchModeNative, AgentID: "agent-7", State: "done"})
	enqueueGroupJob(t, repo, "tree-batch-3", "tree-c")
	insertTreeDecision(t, db, "tree-batch-3", "tree-b", "pandorx")

	tree, err := repo.Descendants(ctx, "tree-root")
	if err != nil {
		t.Fatalf("descendants: %v", err)
	}
	if tree.Truncated || len(tree.Nodes) != 4 {
		t.Fatalf("tree = %+v, want four untruncated nodes", tree)
	}
	if tree.Nodes[0].JobID != "tree-root" || tree.Nodes[0].Depth != 0 || tree.Nodes[1].BatchID != "tree-batch-1" ||
		tree.Nodes[2].Depth != 2 || tree.Nodes[3].JobID != "tree-c" || tree.Nodes[3].Depth != 3 || tree.Nodes[3].BatchID != "tree-batch-3" {
		t.Fatalf("nodes = %+v", tree.Nodes)
	}
	batches := make(map[string]delegate_jobs.DelegationTreeBatch)
	for _, batch := range tree.Batches {
		batches[batch.BatchID] = batch
	}
	if first := batches["tree-batch-1"]; !first.Sealed || first.Outcome != project.ChildBatchOutcomeCompleted || first.Mode != project.ChildBatchModePandorx ||
		len(first.Units) != 1 || first.Units[0].JobID != "tree-a" || first.Units[0].State != "queued" {
		t.Fatalf("batch 1 = %+v", first)
	}
	if second := batches["tree-batch-2"]; !second.Sealed || second.Outcome != project.ChildBatchOutcomeHostOwned || second.Mode != project.ChildBatchModeNative ||
		len(second.Units) != 2 || second.Units[0].AgentID != "agent-7" || second.Units[1].JobID != "tree-b" {
		t.Fatalf("batch 2 = %+v", second)
	}
	if partial := batches["tree-batch-3"]; partial.Sealed || partial.Outcome != "" || len(partial.Units) != 1 || partial.Units[0].JobID != "tree-c" {
		t.Fatalf("partial batch = %+v", partial)
	}

	ancestors, err := repo.Ancestors(ctx, "tree-c")
	if err != nil || len(ancestors) != 3 || ancestors[0].JobID != "tree-b" || ancestors[2].JobID != "tree-root" || ancestors[2].Depth != 3 {
		t.Fatalf("ancestors = %+v, %v", ancestors, err)
	}
	if depth, err := repo.Depth(ctx, "tree-c"); err != nil || depth != 3 {
		t.Fatalf("depth of tree-c = %d, %v; want 3", depth, err)
	}
	if _, err := repo.Descendants(ctx, "missing-root"); !errors.Is(err, delegate_jobs.ErrNotFound) {
		t.Fatalf("missing root = %v, want ErrNotFound", err)
	}
}

func TestDelegationTreeCutsCyclesAndReadsLegacyDecisions(t *testing.T) {
	db, repo := openChildDecisionTestRepo(t)
	ctx := context.Background()
	// A corrupted relation makes the root its own child: the walk stops at the
	// bound and reports the cut instead of looping.
	enqueueGroupJob(t, repo, "cycle-batch", "cycle-root")
	insertChildDecision(t, db, "cycle-batch", "cycle-root")
	tree, err := repo.Descendants(ctx, "cycle-root")
	if err != nil || !tree.Truncated || len(tree.Nodes) != 1 || tree.Nodes[0].JobID != "cycle-root" {
		t.Fatalf("cycle tree = %+v, %v; want the root once and truncated", tree, err)
	}
	if batch := tree.Batches[0]; batch.Mode != project.ChildBatchModePandorx || batch.Sealed {
		t.Fatalf("legacy cycle batch = %+v, want default mode and an open ledger", batch)
	}
	if ancestors, err := repo.Ancestors(ctx, "cycle-root"); err != nil || len(ancestors) != 0 {
		t.Fatalf("ancestors on a cycle = %+v, %v; want the target only", ancestors, err)
	}

	// A decision written before v16 has no mode or results: it reads as a
	// pandorx batch with an open ledger, and its dispatched child stays visible.
	enqueueJob(t, repo, "legacy-parent")
	enqueueGroupJob(t, repo, "legacy-batch", "legacy-child")
	insertChildDecision(t, db, "legacy-batch", "legacy-parent")
	legacy, err := repo.Descendants(ctx, "legacy-parent")
	if err != nil || len(legacy.Nodes) != 2 || legacy.Truncated {
		t.Fatalf("legacy tree = %+v, %v", legacy, err)
	}
	batch := legacy.Batches[0]
	if batch.Mode != project.ChildBatchModePandorx || batch.Sealed || len(batch.Units) != 1 || batch.Units[0].JobID != "legacy-child" {
		t.Fatalf("legacy batch = %+v", batch)
	}
}
