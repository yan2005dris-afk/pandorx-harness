package ipc

import (
	"context"
	"fmt"
)

// ReviewDecisionResultSchema is the versioned result of a review decision.
const ReviewDecisionResultSchema = "pandorx.studio.review_decision_result/v1"

// ReviewDecisionRequest is the decision sent over the subscription of the Job
// that awaits review. ExpectedReviewRevision is the revision the client read.
type ReviewDecisionRequest struct {
	Decision               string `json:"decision"`
	Feedback               string `json:"feedback,omitempty"`
	CommandID              string `json:"command_id,omitempty"`
	ExpectedReviewRevision int    `json:"expected_review_revision,omitempty"`
}

// ReviewTransition is the durable state observed after the decision: Confirmed
// is false when the decision was accepted but nothing left the checkpoint yet.
type ReviewTransition struct {
	Confirmed    bool   `json:"confirmed"`
	LineageID    string `json:"lineage_id,omitempty"`
	LineageState string `json:"lineage_state,omitempty"`
	JobState     string `json:"job_state,omitempty"`
	ApprovalID   string `json:"approval_id,omitempty"`
	TaskSlug     string `json:"task_slug,omitempty"`
	TaskStatus   string `json:"task_status,omitempty"`
	TaskRevision int64  `json:"task_revision,omitempty"`
}

// ReviewDecisionResult separates the acceptance from the observed transition.
type ReviewDecisionResult struct {
	Schema     string           `json:"schema"`
	CommandID  string           `json:"command_id,omitempty"`
	Accepted   bool             `json:"accepted"`
	Transition ReviewTransition `json:"transition"`
}

// ReviewJob sends one review decision over the subscription of the followed Job.
func (c *jobSubscriptionClient) ReviewJob(ctx context.Context, request ReviewDecisionRequest) (ReviewDecisionResult, error) {
	raw, _, err := c.request(ctx, "jobs/review", "review", ProtocolParams{
		Decision: request.Decision, Feedback: request.Feedback, CommandID: request.CommandID,
		ExpectedReviewRevision: request.ExpectedReviewRevision,
	})
	if err != nil {
		return ReviewDecisionResult{}, err
	}
	var result ReviewDecisionResult
	if err := decodeResult(raw, &result); err != nil {
		return ReviewDecisionResult{}, err
	}
	if result.Schema != ReviewDecisionResultSchema {
		return ReviewDecisionResult{}, fmt.Errorf("ipc: unexpected review result schema %q", result.Schema)
	}
	return result, nil
}

// ReviewJob sends one review decision over the subscription of the followed Job.
func (s *Session) ReviewJob(ctx context.Context, request ReviewDecisionRequest) (ReviewDecisionResult, error) {
	return s.client.ReviewJob(ctx, request)
}
