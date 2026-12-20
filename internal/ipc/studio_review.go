package ipc

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/delegation"
	"github.com/yan2005dris-afk/pandorx/internal/pdd"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	"github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/state"
	ipcclient "github.com/yan2005dris-afk/pandorx/pkg/ipc"
)

// errReviewLineageNotFound reports a review whose lineage is not in the workspace.
var errReviewLineageNotFound = errors.New("studio: the review lineage was not found")

// handleStudioReview serves jobs/review: a human decided the review of the
// followed Job, and the broker applies it with the same governed use case the
// CLI runs. The answer separates the acceptance from the observed transition.
func (s *jobStdioSession) handleStudioReview(ctx context.Context, params jobProtocolParams) (any, *jobRPCError) {
	decision := strings.TrimSpace(params.Decision)
	switch decision {
	case "approve", "reject", "request_changes":
	default:
		return nil, rpcError(-32602, "invalid params", "invalid_params")
	}
	feedback := strings.TrimSpace(params.Feedback)
	if decision == "request_changes" && feedback == "" {
		return nil, rpcError(-32602, "feedback is required when requesting changes", "invalid_params")
	}
	if err := delegation.RequireParentOrchestrator("review"); err != nil {
		return nil, rpcError(-32003, "delegation not authorized", "unauthorized")
	}

	job, err := getJobReadOnly(ctx, s.dbPath, params.JobID)
	if err != nil {
		_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: read review job %s failed: %v\n", params.JobID, err)
		return nil, rpcError(-32000, "review unavailable", "internal_error")
	}
	ln, err := s.loadReviewLineage(ctx, job.LineageID)
	if err != nil {
		if errors.Is(err, errReviewLineageNotFound) {
			return nil, rpcError(-32004, "lineage not found", "lineage_not_found")
		}
		_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: read review lineage %s failed: %v\n", job.LineageID, err)
		return nil, rpcError(-32000, "review unavailable", "internal_error")
	}
	reviewRevision := ln.EnsureReviewRevision()
	if params.ExpectedReviewRevision > 0 && params.ExpectedReviewRevision != reviewRevision {
		return nil, staleReviewError(params, int64(params.ExpectedReviewRevision), int64(reviewRevision))
	}

	if DelegationConfigBuilder == nil {
		return nil, rpcError(-32000, "review unavailable", "internal_error")
	}
	cfg, sink, closeSink, err := DelegationConfigBuilder(ctx, s.workspace, s.dbPath, s.diagnostics)
	if err != nil {
		_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: compose the review of %s failed: %v\n", params.JobID, err)
		return nil, rpcError(-32000, "review unavailable", "internal_error")
	}
	defer closeSink()
	if cfg.Approvals == nil || cfg.Jobs == nil {
		return nil, rpcError(-32000, "review unavailable", "internal_error")
	}
	// The decision mutates this copy: read it through the composed sink.
	ln, err = sink.Load(ctx, job.LineageID)
	if err != nil || ln == nil {
		return nil, rpcError(-32004, "lineage not found", "lineage_not_found")
	}
	if ln.State != state.StateAwaitingReviewApproval {
		// A repeated command is allowed when its decision is already durable.
		_, approvalErr := cfg.Approvals.GetByProposal(ctx, pdd.ProposalRef{
			LineageID: ln.ID, Kind: pdd.ProposalKindReview, Revision: reviewRevision,
		})
		switch {
		case errors.Is(approvalErr, pdd.ErrApprovalNotFound):
			return nil, rpcError(-32002, "the lineage is not awaiting review", "invalid_state")
		case approvalErr != nil:
			_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: read the review approval of %s failed: %v\n", params.JobID, approvalErr)
			return nil, rpcError(-32000, "review unavailable", "internal_error")
		}
	}
	if _, err := delegation.DecideReview(ctx, cfg, ln, decision, feedback, strings.TrimSpace(params.CommandID)); err != nil {
		switch {
		case errors.Is(err, pdd.ErrApprovalConflict):
			return nil, rpcError(-32006, "the review command was already used", "duplicate_command")
		case errors.Is(err, pdd.ErrApprovalNotFound):
			return nil, rpcError(-32002, "the review is not pending", "invalid_state")
		default:
			_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: jobs/review failed for %s: %v\n", params.JobID, err)
			return nil, rpcError(-32000, "review unavailable", "internal_error")
		}
	}
	result, err := s.reviewDecisionResult(ctx, cfg, ln, reviewRevision, strings.TrimSpace(params.CommandID))
	if err != nil {
		_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: read the review result of %s failed: %v\n", params.JobID, err)
		return nil, rpcError(-32000, "review unavailable", "internal_error")
	}
	return result, nil
}

// loadReviewLineage reads the lineage of the review with a read-only handle,
// before the heavier delegation composition.
func (s *jobStdioSession) loadReviewLineage(ctx context.Context, lineageID string) (*lineage.Lineage, error) {
	if strings.TrimSpace(lineageID) == "" {
		return nil, errReviewLineageNotFound
	}
	db, err := sqlite.OpenReadOnly(s.dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	ln, err := runner.NewLineageStoreSQLite(db).Load(ctx, lineageID)
	if err != nil {
		return nil, err
	}
	if ln == nil {
		return nil, errReviewLineageNotFound
	}
	return ln, nil
}

// staleReviewError refuses a decision on a revision the client did not read.
func staleReviewError(params jobProtocolParams, expected, current int64) *jobRPCError {
	return &jobRPCError{Code: -32005, Message: "the review revision moved", Data: map[string]any{
		"protocol": params.Protocol, "version": 1, "type": "error", "request_id": params.RequestID,
		"error": map[string]any{"code": "stale_version", "details": map[string]any{"expected": expected, "current": current}},
	}}
}

// reviewDecisionResult reports two separate facts (S7): the decision was
// accepted, and whether the durable transition was observed. Acceptance is the
// approval row; confirmation is an applied approval whose lineage left the
// checkpoint (or advanced to another review revision).
func (s *jobStdioSession) reviewDecisionResult(ctx context.Context, cfg delegation.DelegationConfig, ln *lineage.Lineage, reviewRevision int, commandID string) (ipcclient.ReviewDecisionResult, error) {
	result := ipcclient.ReviewDecisionResult{Schema: ipcclient.ReviewDecisionResultSchema, CommandID: commandID}
	result.Transition.LineageID = ln.ID
	approval, err := cfg.Approvals.GetByProposal(ctx, pdd.ProposalRef{
		LineageID: ln.ID, Kind: pdd.ProposalKindReview, Revision: reviewRevision,
	})
	if errors.Is(err, pdd.ErrApprovalNotFound) {
		return result, nil
	}
	if err != nil {
		return ipcclient.ReviewDecisionResult{}, err
	}
	result.Accepted = true
	result.Transition.ApprovalID = approval.ID
	if current, err := cfg.Sink.Load(ctx, ln.ID); err == nil && current != nil {
		result.Transition.LineageState = string(current.State)
		result.Transition.Confirmed = approval.State == pdd.ApprovalApplied &&
			(current.State != state.StateAwaitingReviewApproval || current.EnsureReviewRevision() != reviewRevision)
	}
	if ln.ReviewJobID != "" {
		if job, err := cfg.Jobs.Get(ctx, ln.ReviewJobID); err == nil {
			result.Transition.JobState = job.State
		}
	}
	if approval.TaskSlug != "" && cfg.PDDTasks != nil {
		if task, err := cfg.PDDTasks.GetTaskBySlug(ctx, approval.TaskSlug); err == nil {
			result.Transition.TaskSlug = task.Slug
			result.Transition.TaskStatus = string(task.Status)
			result.Transition.TaskRevision = task.Revision
		}
	}
	return result, nil
}
