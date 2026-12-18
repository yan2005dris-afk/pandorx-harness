// Package refinement is the application boundary of the versioned refinement
// approvals (ADR 0039): the plan and review checkpoints consume its Ledger.
package refinement

import (
	"context"
	"fmt"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
)

// Ledger is the durable approval ledger consumed by the checkpoints. Claim
// returns the stored approval and whether this caller owns the decision work;
// MarkApplied closes it once the decision is durable.
type Ledger interface {
	Claim(ctx context.Context, req domain.ApprovalRequest) (domain.Approval, bool, error)
	GetByProposal(ctx context.Context, ref domain.ProposalRef) (domain.Approval, error)
	MarkApplied(ctx context.Context, id string, taskRevision int64) (domain.Approval, error)
}

// Outcome is the ledger gate of one checkpoint decision.
type Outcome struct {
	Approval domain.Approval
	// Run means this caller owns the decision work; Reconcile means the
	// checkpoint already carries it and only the projection is missing
	// (ADR 0039 D4). Neither runs a provider or appends a step.
	Run       bool
	Reconcile bool
}

// PendingLease bounds how long a pending approval of a process that never
// finished blocks a retry. After it expires an explicit retry takes over.
const PendingLease = 10 * time.Minute

// Claim records req in the ledger and decides who owns the work.
// proposalDecided says the checkpoint already carries the decision (a crashed
// process or a pre-ledger lineage), so a pending row can be reconciled. A nil
// ledger keeps the pre-ledger behaviour: every caller runs.
func Claim(ctx context.Context, ledger Ledger, req domain.ApprovalRequest, proposalDecided bool) (Outcome, error) {
	if ledger == nil {
		return Outcome{Run: true}, nil
	}
	approval, claimed, err := ledger.Claim(ctx, req)
	if err != nil {
		return Outcome{}, err
	}
	if claimed {
		// A decided proposal is only reconciled; otherwise this caller runs.
		return Outcome{Approval: approval, Run: !proposalDecided, Reconcile: proposalDecided}, nil
	}
	switch approval.State {
	case domain.ApprovalApplied:
		return Outcome{Approval: approval}, nil
	case domain.ApprovalPending:
		if proposalDecided {
			return Outcome{Approval: approval, Reconcile: true}, nil
		}
		if time.Since(approval.CreatedAt) >= PendingLease {
			// The process that claimed it died: an explicit retry takes over.
			return Outcome{Approval: approval, Run: true}, nil
		}
		return Outcome{}, fmt.Errorf("refinement approval %s for %s is pending in another process; retry after %s", approval.ID, approval.Proposal, PendingLease)
	}
	return Outcome{}, fmt.Errorf("refinement approval %s has unknown state %q", approval.ID, approval.State)
}

// MarkApplied closes the approval once its decision is durable.
func MarkApplied(ctx context.Context, ledger Ledger, approval domain.Approval) error {
	return MarkAppliedAt(ctx, ledger, approval, 0)
}

// MarkAppliedAt closes the approval once its decision and task projection are
// durable, storing the task revision the projection produced.
func MarkAppliedAt(ctx context.Context, ledger Ledger, approval domain.Approval, taskRevision int64) error {
	if ledger == nil || approval.ID == "" {
		return nil
	}
	if _, err := ledger.MarkApplied(ctx, approval.ID, taskRevision); err != nil {
		return fmt.Errorf("refinement approval: mark %s applied: %w", approval.ID, err)
	}
	return nil
}

// NewRequest builds and normalizes the approval request of one decision. An
// empty key derives the deterministic default from the proposal and decision.
func NewRequest(lineageID string, kind domain.ProposalKind, revision int, taskSlug, decision, feedback, key string) (domain.ApprovalRequest, error) {
	var mapped domain.ApprovalDecision
	switch decision {
	case "approve":
		mapped = domain.DecisionApprove
	case "reject":
		mapped = domain.DecisionReject
	case "request_changes":
		mapped = domain.DecisionRequestChanges
	default:
		return domain.ApprovalRequest{}, fmt.Errorf("refinement approval: unsupported decision %q (want approve, reject or request_changes)", decision)
	}
	return domain.ApprovalRequest{
		Proposal:       domain.ProposalRef{LineageID: lineageID, Kind: kind, Revision: revision},
		TaskSlug:       taskSlug,
		Decision:       mapped,
		Feedback:       feedback,
		IdempotencyKey: key,
	}.Normalize()
}
