package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/refinement"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	platformsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func openApprovalTestDB(t *testing.T) *platformsqlite.DB {
	t.Helper()
	db, err := platformsqlite.Open(filepath.Join(t.TempDir(), "pandorx.db"), platformsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func approvalTestRequest() pdddomain.ApprovalRequest {
	return pdddomain.ApprovalRequest{
		Proposal: pdddomain.ProposalRef{LineageID: "lin-1", Kind: pdddomain.ProposalKindPlan, Revision: 1},
		TaskSlug: "versioned-refinement-a35",
		Decision: pdddomain.DecisionApprove,
	}
}

func TestApprovalStoreClaimIsIdempotent(t *testing.T) {
	db := openApprovalTestDB(t)
	repo := NewApprovalStoreSQLite(db)
	ctx := context.Background()

	first, claimed, err := repo.Claim(ctx, approvalTestRequest())
	if err != nil || !claimed {
		t.Fatalf("first Claim = claimed %v, err %v; want the first writer", claimed, err)
	}
	if first.State != pdddomain.ApprovalPending || first.TaskRevision != 0 || first.AppliedAt != nil {
		t.Fatalf("first approval = %+v, want a pending row", first)
	}
	if retry, claimed, err := repo.Claim(ctx, approvalTestRequest()); err != nil || claimed || retry.ID != first.ID {
		t.Fatalf("retry Claim = %+v claimed %v err %v; want the stored row", retry, claimed, err)
	}
	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM refinement_approvals`).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("approval rows = %d (err %v), want 1", rows, err)
	}

	applied, err := repo.MarkApplied(ctx, first.ID, 4)
	if err != nil || applied.State != pdddomain.ApprovalApplied || applied.TaskRevision != 4 || applied.AppliedAt == nil {
		t.Fatalf("MarkApplied = %+v, %v; want applied at task revision 4", applied, err)
	}
	if _, err := repo.MarkApplied(ctx, first.ID, 5); !errors.Is(err, pdddomain.ErrApprovalConflict) {
		t.Fatalf("MarkApplied with another revision error = %v, want a conflict", err)
	}
	if after, claimed, err := repo.Claim(ctx, approvalTestRequest()); err != nil || claimed || after.ID != first.ID || after.TaskRevision != 4 {
		t.Fatalf("Claim after apply = %+v claimed %v err %v; want the applied row", after, claimed, err)
	}
}

func TestApprovalStoreRejectsSecondDecisionForRevision(t *testing.T) {
	repo := NewApprovalStoreSQLite(openApprovalTestDB(t))
	ctx := context.Background()
	first, _, err := repo.Claim(ctx, approvalTestRequest())
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}
	second := approvalTestRequest()
	second.Decision = pdddomain.DecisionReject
	reused := second
	reused.IdempotencyKey = first.IdempotencyKey
	for name, req := range map[string]pdddomain.ApprovalRequest{"second decision": second, "reused key": reused} {
		_, _, err := repo.Claim(ctx, req)
		var conflict *pdddomain.ApprovalConflictError
		if !errors.Is(err, pdddomain.ErrApprovalConflict) || !errors.As(err, &conflict) {
			t.Fatalf("%s error = %v, want a typed approval conflict", name, err)
		}
	}
}

func TestApprovalPendingLeaseAndReconcile(t *testing.T) {
	db := openApprovalTestDB(t)
	repo := NewApprovalStoreSQLite(db)
	ctx := context.Background()
	approval, _, err := repo.Claim(ctx, approvalTestRequest())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := refinement.Claim(ctx, repo, approvalTestRequest(), false); err == nil || !strings.Contains(err.Error(), "pending in another process") {
		t.Fatalf("fresh pending retry error = %v, want the pending-process guard", err)
	}
	stale := time.Now().UTC().Add(-refinement.PendingLease - time.Minute)
	if _, err := db.ExecContext(ctx, `UPDATE refinement_approvals SET created_at = ? WHERE id = ?`, stale, approval.ID); err != nil {
		t.Fatal(err)
	}
	if outcome, err := refinement.Claim(ctx, repo, approvalTestRequest(), false); err != nil || !outcome.Run || outcome.Approval.ID != approval.ID {
		t.Fatalf("retry after lease = %+v, %v; want the retry to own the work", outcome, err)
	}
	// A decided checkpoint reconciles instead of re-running.
	if reconcile, err := refinement.Claim(ctx, repo, approvalTestRequest(), true); err != nil || !reconcile.Reconcile || reconcile.Run {
		t.Fatalf("decided pending = %+v, %v; want reconciliation", reconcile, err)
	}
}

func TestApprovalStoreGetAndList(t *testing.T) {
	repo := NewApprovalStoreSQLite(openApprovalTestDB(t))
	ctx := context.Background()

	plan, _, err := repo.Claim(ctx, approvalTestRequest())
	if err != nil {
		t.Fatalf("Claim plan: %v", err)
	}
	reviewReq := approvalTestRequest()
	reviewReq.Proposal.Kind = pdddomain.ProposalKindReview
	reviewReq.Decision = pdddomain.DecisionRequestChanges
	reviewReq.Feedback = "fix S2"
	review, _, err := repo.Claim(ctx, reviewReq)
	if err != nil {
		t.Fatalf("Claim review: %v", err)
	}
	if _, err := repo.MarkApplied(ctx, review.ID, 0); err != nil {
		t.Fatalf("MarkApplied review: %v", err)
	}
	other := approvalTestRequest()
	other.Proposal.LineageID = "lin-2"
	other.TaskSlug = "other-task"
	if _, _, err := repo.Claim(ctx, other); err != nil {
		t.Fatalf("Claim other: %v", err)
	}

	if got, err := repo.GetByProposal(ctx, plan.Proposal); err != nil || got.ID != plan.ID {
		t.Fatalf("GetByProposal = %+v, %v; want %s", got, err, plan.ID)
	}
	missing := pdddomain.ProposalRef{LineageID: "lin-1", Kind: pdddomain.ProposalKindPlan, Revision: 9}
	if _, err := repo.GetByProposal(ctx, missing); !errors.Is(err, pdddomain.ErrApprovalNotFound) {
		t.Fatalf("GetByProposal missing error = %v, want ErrApprovalNotFound", err)
	}
	if all, err := repo.List(ctx, "", ""); err != nil || len(all) != 3 {
		t.Fatalf("List all = %d rows (err %v), want 3", len(all), err)
	}
	if byTask, err := repo.List(ctx, "versioned-refinement-a35", ""); err != nil || len(byTask) != 2 {
		t.Fatalf("List by task = %d rows (err %v), want 2", len(byTask), err)
	}
	if applied, err := repo.List(ctx, "", pdddomain.ApprovalApplied); err != nil || len(applied) != 1 || applied[0].ID != review.ID {
		t.Fatalf("List applied = %+v (err %v), want only %s", applied, err, review.ID)
	}
}
