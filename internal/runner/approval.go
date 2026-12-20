package runner

import (
	"context"
	"errors"

	"github.com/yan2005dris-afk/pandorx/internal/pdd"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
	"github.com/yan2005dris-afk/pandorx/internal/state"
)

// claimApproval records one checkpoint decision and reports who owns the work.
func (s *RunFlowService) claimApproval(ctx context.Context, req RunFlowRequest, lineage *orchestration.Lineage, kind pdd.ProposalKind, revision int, decision, feedback string) (pdd.Outcome, error) {
	request, err := pdd.NewRequest(lineage.ID, kind, revision, lineage.SQLitePlanSlug, decision, feedback, req.ApprovalKey)
	if err != nil {
		return pdd.Outcome{}, err
	}
	return pdd.Claim(ctx, s.approvals, request, false)
}

// resolveRecordedApproval answers a decision on a checkpoint that is no longer
// awaiting it: a retry returns the stored approval and a different decision is
// a typed conflict. No ledger row means the caller keeps its pre-ledger error.
func (s *RunFlowService) resolveRecordedApproval(ctx context.Context, req RunFlowRequest, lineage *orchestration.Lineage, kind pdd.ProposalKind, revision int, decision, feedback string, proposalDecided bool) (bool, *RunFlowResult, error) {
	if s.approvals == nil {
		return false, nil, nil
	}
	ref := pdd.ProposalRef{LineageID: lineage.ID, Kind: kind, Revision: revision}
	if _, err := s.approvals.GetByProposal(ctx, ref); err != nil {
		if errors.Is(err, pdd.ErrApprovalNotFound) {
			return false, nil, nil
		}
		return false, nil, err
	}
	request, err := pdd.NewRequest(lineage.ID, kind, revision, lineage.SQLitePlanSlug, decision, feedback, req.ApprovalKey)
	if err != nil {
		return false, nil, err
	}
	outcome, err := pdd.Claim(ctx, s.approvals, request, proposalDecided)
	if err != nil {
		return false, nil, err
	}
	if outcome.Run {
		return false, nil, nil
	}
	if outcome.Reconcile {
		// The checkpoint already carries the decision; run_flow has no task
		// projection here, so it only closes the ledger row.
		if err := pdd.MarkApplied(ctx, s.approvals, outcome.Approval); err != nil {
			return false, nil, err
		}
	}
	return true, replayResult(lineage, outcome.Approval), nil
}

func (s *RunFlowService) resolveRecordedPlanApproval(ctx context.Context, req RunFlowRequest, lineage *orchestration.Lineage) (bool, *RunFlowResult, error) {
	if req.PlanRevision < 1 || req.PlanRevision > len(lineage.PlanRevisions) {
		return false, nil, nil
	}
	decided := lineage.PlanRevisions[req.PlanRevision-1].Decision != ""
	return s.resolveRecordedApproval(ctx, req, lineage, pdd.ProposalKindPlan, req.PlanRevision, req.PlanDecision, req.PlanFeedback, decided)
}

func (s *RunFlowService) resolveRecordedReviewApproval(ctx context.Context, req RunFlowRequest, lineage *orchestration.Lineage) (bool, *RunFlowResult, error) {
	revision := lineage.EnsureReviewRevision()
	decided := lineage.State != state.StateAwaitingReviewApproval
	return s.resolveRecordedApproval(ctx, req, lineage, pdd.ProposalKindReview, revision, req.ReviewDecision, req.ReviewFeedback, decided)
}

// applyApproval projects one approved checkpoint revision onto its task and
// closes the ledger row with the task revision it produced. Without a
// projector the approval closes with no task revision, as before the
// projection existed (ADR 0039 D5).
func (s *RunFlowService) applyApproval(ctx context.Context, lineage *orchestration.Lineage, approval pdd.Approval) error {
	taskRevision := int64(0)
	if s.projector != nil && approval.ID != "" {
		revision, err := s.projector.Apply(ctx, approval, pdd.Projection{
			TaskSlug: approval.TaskSlug, LineageID: lineage.ID, ChatSessionID: lineage.ChatSessionID,
		})
		if err != nil {
			return err
		}
		taskRevision = revision
	}
	return pdd.MarkAppliedAt(ctx, s.approvals, approval, taskRevision)
}

// replayResult is the stored outcome of an already recorded decision.
func replayResult(lineage *orchestration.Lineage, approval pdd.Approval) *RunFlowResult {
	result := &RunFlowResult{
		Lineage: lineage, StepsExecuted: len(lineage.StepsList()),
		TerminalState: lineage.State, ApprovalID: approval.ID, Replayed: true,
	}
	if n := len(lineage.PlanRevisions); n > 0 {
		result.PlanRevision = lineage.PlanRevisions[n-1].Revision
	}
	return result
}
