package domain

import "fmt"

// State is the high-level state of a Lineage. Pandorx implements a
// pragmatic subset of the gentle-ai transaction state machine; the full
// 11-state machine lives in gentle-ai/reviewtransaction/transaction.go and
// is overkill for the v0.1 vertical MVP.
//
// State transitions:
//
//	StatePlanning
//	  -> StateAwaitingPlanApproval (Planner produced a PDD plan)
//	  -> StateImplementing   (legacy flow or approved plan)
//	StateAwaitingPlanApproval
//	  -> StatePlanning       (human requested a new plan revision)
//	  -> StateImplementing   (human approved the current revision)
//	  -> StateInvalidated    (human rejected the current revision)
//	StateImplementing
//	  -> StateReviewing      (implementer produced artifacts)
//	StateReviewing
//	  -> StateApproved       (every selected lens emitted no findings or
//	                          only findings within correction budget)
//	  -> StateCorrectionRequired (a lens emitted fixable findings within
//	                              budget)
//	  -> StateEscalated      (a lens emitted findings beyond budget, or a
//	                          reviewer emitted a fail verdict)
//	  -> StateInvalidated    (provider error, contract violation, manual
//	                          abandon)
//	StateCorrectionRequired
//	  -> StateImplementing   (correction implementer re-runs; budget
//	                          decremented)
//	  -> StateEscalated      (correction budget exhausted)
//	  -> StateInvalidated    (correction implementer emitted fail verdict)
//	StateApproved
//	  -> terminal
//	StateEscalated
//	  -> terminal
//	StateInvalidated
//	  -> terminal
type State string

const (
	StatePlanning               State = "planning"
	StateAwaitingPlanApproval   State = "awaiting_plan_approval"
	StateImplementing           State = "implementing"
	StateReviewing              State = "reviewing"
	StateCorrectionRequired     State = "correction_required"
	StateApproved               State = "approved"
	StateEscalated              State = "escalated"
	StateInvalidated            State = "invalidated"
	StateAwaitingReviewApproval State = "awaiting_review_approval"
	StateNeedsInput             State = "needs_input"
)

// Terminal reports whether s is a terminal state (no further transitions
// allowed).
func (s State) Terminal() bool {
	switch s {
	case StateApproved, StateEscalated, StateInvalidated:
		return true
	}
	return false
}

// AllowedTransition returns nil if the transition from -> to is permitted
// by the state machine, or a descriptive error otherwise. The check is
// deliberately strict: any unknown pair fails closed, even if it would be
// harmless, so a bug in the caller surfaces immediately.
func AllowedTransition(from, to State) error {
	if from == to {
		return fmt.Errorf("state: self-transition %q not allowed", from)
	}
	switch from {
	case StatePlanning:
		if to != StateImplementing && to != StateAwaitingPlanApproval && to != StateApproved && to != StateInvalidated && to != StateEscalated {
			return fmt.Errorf("state: %q cannot transition to %q", from, to)
		}
	case StateAwaitingPlanApproval:
		switch to {
		case StatePlanning, StateImplementing, StateInvalidated, StateEscalated:
			// A revision returns to planning; approval alone advances to implementation.
			// Escalated is the terminal result of an exhausted execution budget.
		default:
			return fmt.Errorf("state: %q cannot transition to %q", from, to)
		}
	case StateAwaitingReviewApproval:
		switch to {
		case StateReviewing, StateImplementing, StateInvalidated, StateEscalated:
			// ok: awaiting review approval → reviewing (approve), implementing (request_changes),
			// → invalidated/escalated (reject)
		default:
			return fmt.Errorf("state: %q cannot transition to %q", from, to)
		}
	case StateImplementing:
		switch to {
		case StateAwaitingReviewApproval, StateNeedsInput, StateReviewing, StateInvalidated, StateAwaitingPlanApproval, StateEscalated:
			// ok: implementing → awaiting_review_approval (human checkpoint),
			// → needs_input (implementer asks consequential question),
			// → reviewing (direct path, when RequireReviewApproval is not set),
			// → invalidated (hard failure), → awaiting_plan_approval
			// when the Implementer reports plan incoherente, → escalated when
			// the execution budget is exhausted (ADR 0046 D5).
		default:
			return fmt.Errorf("state: %q cannot transition to %q", from, to)
		}
	case StateNeedsInput:
		switch to {
		case StateImplementing, StateInvalidated, StateEscalated:
			// ok: answering resumes implementing; can also be rejected/invalidated
		default:
			return fmt.Errorf("state: %q cannot transition to %q", from, to)
		}
	case StateReviewing:
		switch to {
		case StateApproved, StateCorrectionRequired, StateEscalated, StateInvalidated, StateAwaitingReviewApproval:
			// ok
		default:
			return fmt.Errorf("state: %q cannot transition to %q", from, to)
		}
	case StateCorrectionRequired:
		switch to {
		case StateImplementing, StateEscalated, StateInvalidated:
			// ok
		default:
			return fmt.Errorf("state: %q cannot transition to %q", from, to)
		}
	case StateApproved, StateEscalated, StateInvalidated:
		return fmt.Errorf("state: %q is terminal, cannot transition", from)
	default:
		return fmt.Errorf("state: unknown source state %q", from)
	}
	return nil
}

// MaxCorrectionChangedLines is the correction budget adopted from the
// gentle-ai contract (gentle-ai/reviewtransaction.MaxCorrectionChangedLines).
// A Lineage may execute at most this many changed lines worth of
// correction before escalating; the implementer measures the size of the
// correction against this constant.
const MaxCorrectionChangedLines = 200
