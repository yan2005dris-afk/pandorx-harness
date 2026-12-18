package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ProposalKind identifies the checkpoint that produced a refinement proposal.
type ProposalKind string

const ProposalKindPlan, ProposalKindReview ProposalKind = "plan", "review"

func (k ProposalKind) Valid() bool { return k == ProposalKindPlan || k == ProposalKindReview }

// ProposalRef identifies one immutable revision of a checkpoint proposal.
// Proposal and task revisions are different counters (ADR 0039 D5).
type ProposalRef struct {
	LineageID string       `json:"lineage_id"`
	Kind      ProposalKind `json:"kind"`
	Revision  int          `json:"revision"`
}

func (r ProposalRef) Validate() error {
	switch {
	case strings.TrimSpace(r.LineageID) == "":
		return errors.New("refinement approval: lineage id is required")
	case !r.Kind.Valid():
		return fmt.Errorf("refinement approval: invalid proposal kind %q (want plan or review)", r.Kind)
	case r.Revision <= 0:
		return fmt.Errorf("refinement approval: proposal revision must be positive, got %d", r.Revision)
	}
	return nil
}

func (r ProposalRef) String() string { return fmt.Sprintf("%s/%s@%d", r.LineageID, r.Kind, r.Revision) }

// ApprovalDecision is the explicit command decision on a proposal. Ordinary
// messages never produce one (ADR 0039 D2).
type ApprovalDecision string

const DecisionApprove, DecisionReject, DecisionRequestChanges ApprovalDecision = "approve", "reject", "request_changes"

func (d ApprovalDecision) Valid() bool {
	return d == DecisionApprove || d == DecisionReject || d == DecisionRequestChanges
}

// Verdict maps the decision onto the board verdict. The approval itself stays
// in the ledger (ADR 0039 D7).
func (d ApprovalDecision) Verdict() string {
	switch d {
	case DecisionApprove:
		return "approved"
	case DecisionRequestChanges:
		return "correction_required"
	case DecisionReject:
		return "rejected"
	default:
		return ""
	}
}

// ApprovalState tracks whether the approved work was applied.
type ApprovalState string

const ApprovalPending, ApprovalApplied ApprovalState = "pending", "applied"

// ApprovalRequest is one explicit decision to record for a proposal revision.
type ApprovalRequest struct {
	Proposal       ProposalRef      `json:"proposal"`
	TaskSlug       string           `json:"task_slug,omitempty"`
	Decision       ApprovalDecision `json:"decision"`
	Feedback       string           `json:"feedback,omitempty"`
	IdempotencyKey string           `json:"idempotency_key"`
}

// Normalize trims and validates the request and derives the deterministic
// idempotency key when the caller did not supply one.
func (r ApprovalRequest) Normalize() (ApprovalRequest, error) {
	r.Proposal.LineageID = strings.TrimSpace(r.Proposal.LineageID)
	r.TaskSlug = strings.TrimSpace(r.TaskSlug)
	r.Feedback = strings.TrimSpace(r.Feedback)
	r.IdempotencyKey = strings.TrimSpace(r.IdempotencyKey)
	if err := r.Proposal.Validate(); err != nil {
		return ApprovalRequest{}, err
	}
	if !r.Decision.Valid() {
		return ApprovalRequest{}, fmt.Errorf("refinement approval: invalid decision %q (want approve, reject or request_changes)", r.Decision)
	}
	if r.Decision == DecisionRequestChanges && r.Feedback == "" {
		return ApprovalRequest{}, fmt.Errorf("refinement approval: feedback is required when requesting changes on %s", r.Proposal)
	}
	if r.IdempotencyKey == "" {
		r.IdempotencyKey = DefaultIdempotencyKey(r.Proposal, r.Decision)
	}
	return r, nil
}

// DefaultIdempotencyKey derives the retry key from the proposal identity and
// the decision, so retrying the same command maps to the same approval row.
func DefaultIdempotencyKey(ref ProposalRef, decision ApprovalDecision) string {
	return fmt.Sprintf("refinement:%s:%s:%d:%s", ref.LineageID, ref.Kind, ref.Revision, decision)
}

// requestFingerprintVersion identifies the canonical encoding; changing the
// fields or their meaning must bump it.
const requestFingerprintVersion = "pandorx.refinement.approval/v1"

// RequestHash returns the SHA-256 of the canonical encoding of the normalized
// request. Equivalent requests hash equally; the idempotency key and lifecycle
// fields are excluded.
func RequestHash(req ApprovalRequest) (string, error) {
	normalized, err := req.Normalize()
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal([]any{
		requestFingerprintVersion, normalized.Proposal.LineageID, string(normalized.Proposal.Kind),
		normalized.Proposal.Revision, normalized.TaskSlug, string(normalized.Decision), normalized.Feedback,
	})
	if err != nil {
		return "", fmt.Errorf("refinement approval: encode request fingerprint: %w", err)
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

// Approval is one durable decision row of the refinement ledger.
type Approval struct {
	ID             string           `json:"id"`
	Proposal       ProposalRef      `json:"proposal"`
	TaskSlug       string           `json:"task_slug,omitempty"`
	Decision       ApprovalDecision `json:"decision"`
	Feedback       string           `json:"feedback,omitempty"`
	IdempotencyKey string           `json:"idempotency_key"`
	RequestHash    string           `json:"request_hash"`
	State          ApprovalState    `json:"state"`
	TaskRevision   int64            `json:"task_revision,omitempty"`
	CreatedAt      time.Time        `json:"created_at"`
	AppliedAt      *time.Time       `json:"applied_at,omitempty"`
}

// ErrApprovalConflict marks a retry that cannot reuse the stored approval.
var ErrApprovalConflict = errors.New("refinement approval conflict")

// ErrApprovalNotFound indicates that no approval matches the query.
var ErrApprovalNotFound = errors.New("refinement approval not found")

// ApprovalConflictError reports a key reused with another request or a second
// decision for an already decided proposal revision; nothing was written.
type ApprovalConflictError struct {
	Proposal ProposalRef `json:"proposal"`
	Key      string      `json:"idempotency_key,omitempty"`
	Reason   string      `json:"reason"`
}

func (e *ApprovalConflictError) Error() string {
	return fmt.Sprintf("refinement approval conflict for %s: %s", e.Proposal, e.Reason)
}

func (e *ApprovalConflictError) Unwrap() error { return ErrApprovalConflict }
