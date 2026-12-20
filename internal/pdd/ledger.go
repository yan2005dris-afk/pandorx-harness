package pdd

import (
	"context"
	"fmt"
	"time"
)

// Ledger is the durable approval ledger consumed by the checkpoints. Claim
// returns the stored approval and whether this caller owns the decision work;
// MarkApplied closes it once the decision is durable.
type Ledger interface {
	Claim(ctx context.Context, req ApprovalRequest) (Approval, bool, error)
	GetByProposal(ctx context.Context, ref ProposalRef) (Approval, error)
	MarkApplied(ctx context.Context, id string, taskRevision int64) (Approval, error)
}

// Outcome is the ledger gate of one checkpoint decision.
type Outcome struct {
	Approval Approval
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
func Claim(ctx context.Context, ledger Ledger, req ApprovalRequest, proposalDecided bool) (Outcome, error) {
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
	case ApprovalApplied:
		return Outcome{Approval: approval}, nil
	case ApprovalPending:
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
func MarkApplied(ctx context.Context, ledger Ledger, approval Approval) error {
	return MarkAppliedAt(ctx, ledger, approval, 0)
}

// MarkAppliedAt closes the approval once its decision and task projection are
// durable, storing the task revision the projection produced.
func MarkAppliedAt(ctx context.Context, ledger Ledger, approval Approval, taskRevision int64) error {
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
func NewRequest(lineageID string, kind ProposalKind, revision int, taskSlug, decision, feedback, key string) (ApprovalRequest, error) {
	var mapped ApprovalDecision
	switch decision {
	case "approve":
		mapped = DecisionApprove
	case "reject":
		mapped = DecisionReject
	case "request_changes":
		mapped = DecisionRequestChanges
	default:
		return ApprovalRequest{}, fmt.Errorf("refinement approval: unsupported decision %q (want approve, reject or request_changes)", decision)
	}
	return ApprovalRequest{
		Proposal:       ProposalRef{LineageID: lineageID, Kind: kind, Revision: revision},
		TaskSlug:       taskSlug,
		Decision:       mapped,
		Feedback:       feedback,
		IdempotencyKey: key,
	}.Normalize()
}
