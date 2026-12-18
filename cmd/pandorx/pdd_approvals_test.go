package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	orchs "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	pddsqlite "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	platformsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

type approvalTestWorkspace struct {
	root     string
	ledger   *pddsqlite.ApprovalStoreSQLite
	mirror   *pddsqlite.BoardStoreSQLite
	lineages *orchs.LineageStoreSQLite
}

func newApprovalTestWorkspace(t *testing.T) *approvalTestWorkspace {
	t.Helper()
	t.Setenv("PANDORX_HOME", t.TempDir())
	root := t.TempDir()
	writePDDTestFile(t, root, "pdd/progress/demo.md", "# Plan: Demo\n\nStatus: progress\nRevision: 3\n\n## 1. Scope\n\n- S1: demo.\n")
	initPDDTestRepo(t, root)
	path, err := storage.ProjectDBPath(root)
	if err != nil {
		t.Fatal(err)
	}
	db, err := platformsqlite.Open(path, platformsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return &approvalTestWorkspace{
		root:     root,
		ledger:   pddsqlite.NewApprovalStoreSQLite(db),
		mirror:   pddsqlite.NewBoardStoreSQLite(db),
		lineages: orchs.NewLineageStoreSQLite(db),
	}
}

func (w *approvalTestWorkspace) claim(t *testing.T, slug, lineage string) pdddomain.Approval {
	t.Helper()
	approval, claimed, err := w.ledger.Claim(context.Background(), pdddomain.ApprovalRequest{
		Proposal: pdddomain.ProposalRef{LineageID: lineage, Kind: pdddomain.ProposalKindPlan, Revision: 1},
		TaskSlug: slug, Decision: pdddomain.DecisionApprove,
	})
	if err != nil || !claimed {
		t.Fatalf("claim %s = %+v, %v; want the first writer", lineage, approval, err)
	}
	return approval
}

func TestPddDoctorReportsApprovalFindings(t *testing.T) {
	env := newApprovalTestWorkspace(t)
	ctx := context.Background()

	// Pending, but the living document already records its id.
	projected := env.claim(t, "demo", "lin-doc")
	document, err := os.ReadFile(filepath.Join(env.root, "pdd", "progress", "demo.md"))
	if err != nil {
		t.Fatal(err)
	}
	content, err := pdddomain.RewriteApproval(document, projected.ID)
	if err != nil {
		t.Fatal(err)
	}
	writePDDTestFile(t, env.root, "pdd/progress/demo.md", string(content))

	// Pending, but the lineage plan revision already carries a decision.
	decidedLineage := orchestration.NewLineage("lin-decided", "pdd", "demo")
	decidedLineage.RecordPlanRevision("step-1", "hash-1", "")
	if err := decidedLineage.DecidePlan(1, "approve", ""); err != nil {
		t.Fatal(err)
	}
	if err := env.lineages.Save(ctx, decidedLineage); err != nil {
		t.Fatal(err)
	}
	env.claim(t, "demo", "lin-decided")

	// Applied, but the mirror task has no lineage link.
	if _, err := env.mirror.UpsertTask(ctx, board.Task{Slug: "demo", Title: "Demo", Status: board.TaskStatusProgress}); err != nil {
		t.Fatal(err)
	}
	withoutLineage := env.claim(t, "demo", "lin-no-lineage")
	if _, err := env.ledger.MarkApplied(ctx, withoutLineage.ID, 4); err != nil {
		t.Fatal(err)
	}

	// Applied, but the mirror points at another lineage.
	if _, err := env.mirror.UpsertTask(ctx, board.Task{Slug: "other", Title: "Other", Status: board.TaskStatusProgress, LineageID: "other-lineage"}); err != nil {
		t.Fatal(err)
	}
	mismatched := env.claim(t, "other", "lin-mismatch")
	if _, err := env.ledger.MarkApplied(ctx, mismatched.ID, 4); err != nil {
		t.Fatal(err)
	}

	output, err := executePDDTestCommand(t, env.root, "pdd", "doctor")
	if err == nil {
		t.Fatalf("doctor should report R6 findings (output: %s)", output)
	}
	for _, want := range []string{
		"[R6]", projected.ID, "is pending but the living document already records it",
		decidedLineage.ID, "already has decision approve",
		withoutLineage.ID, "has no lineage_id in the mirror",
		mismatched.ID, "mirror points at",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("doctor output does not contain %q:\n%s", want, output)
		}
	}
}

func TestPddApprovalsAndTaskShowExposeTheApproval(t *testing.T) {
	env := newApprovalTestWorkspace(t)
	ctx := context.Background()
	if _, err := env.mirror.UpsertTask(ctx, board.Task{Slug: "demo", Title: "Demo", Status: board.TaskStatusProgress}); err != nil {
		t.Fatal(err)
	}
	approval := env.claim(t, "demo", "lin-visible")
	if _, err := env.ledger.MarkApplied(ctx, approval.ID, 4); err != nil {
		t.Fatal(err)
	}

	output, err := executePDDTestCommand(t, env.root, "pdd", "approvals", "demo")
	if err != nil {
		t.Fatalf("pdd approvals: %v (%s)", err, output)
	}
	for _, want := range []string{approval.ID, "[applied]", "approve", "lin-visible/plan@1", "task=demo", "task-revision=4", approval.IdempotencyKey} {
		if !strings.Contains(output, want) {
			t.Errorf("pdd approvals output does not contain %q: %s", want, output)
		}
	}

	jsonOutput, err := executePDDTestCommand(t, env.root, "pdd", "approvals", "--json")
	if err != nil || !strings.Contains(jsonOutput, `"count": 1`) || !strings.Contains(jsonOutput, approval.ID) {
		t.Fatalf("pdd approvals --json = %q, %v; want one approval", jsonOutput, err)
	}

	showOutput, err := executePDDTestCommand(t, env.root, "task", "show", "demo")
	if err != nil {
		t.Fatalf("task show: %v (%s)", err, showOutput)
	}
	if !strings.Contains(showOutput, "approval: "+approval.ID) || !strings.Contains(showOutput, "task-revision=4") {
		t.Fatalf("task show output does not name the approval: %s", showOutput)
	}
}
