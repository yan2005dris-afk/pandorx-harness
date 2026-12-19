package domain

import "testing"

func TestStateTerminal(t *testing.T) {
	terminals := []State{StateApproved, StateEscalated, StateInvalidated}
	for _, s := range terminals {
		if !s.Terminal() {
			t.Fatalf("expected %q terminal", s)
		}
	}
	for _, s := range []State{StatePlanning, StateAwaitingPlanApproval, StateImplementing, StateReviewing, StateCorrectionRequired, StateAwaitingReviewApproval, StateNeedsInput} {
		if s.Terminal() {
			t.Fatalf("expected %q non-terminal", s)
		}
	}
}

func TestAllowedTransitions(t *testing.T) {
	type tc struct {
		from, to State
		ok       bool
	}
	cases := []tc{
		// happy path
		{StatePlanning, StateImplementing, true},
		{StatePlanning, StateAwaitingPlanApproval, true},
		{StateAwaitingPlanApproval, StateImplementing, true},
		{StateAwaitingPlanApproval, StateInvalidated, true},
		{StateImplementing, StateAwaitingReviewApproval, true},
		{StateImplementing, StateReviewing, true},
		{StateReviewing, StateApproved, true},
		{StateReviewing, StateCorrectionRequired, true},
		{StateReviewing, StateEscalated, true},
		{StateCorrectionRequired, StateImplementing, true},
		{StateCorrectionRequired, StateEscalated, true},
		// invalidations are always allowed from non-terminal states
		{StatePlanning, StateInvalidated, true},
		{StatePlanning, StateEscalated, true},
		{StateImplementing, StateInvalidated, true},
		{StateImplementing, StateEscalated, true},
		{StateAwaitingPlanApproval, StateEscalated, true},
		{StateReviewing, StateInvalidated, true},
		{StateCorrectionRequired, StateInvalidated, true},
		{StateAwaitingReviewApproval, StateReviewing, true},
		{StateAwaitingReviewApproval, StateImplementing, true},
		{StateAwaitingReviewApproval, StateInvalidated, true},
		{StateAwaitingReviewApproval, StateEscalated, true},
		{StateImplementing, StateNeedsInput, true},
		{StateNeedsInput, StateImplementing, true},
		{StateNeedsInput, StateInvalidated, true},
		{StateNeedsInput, StateEscalated, true},
		{StateNeedsInput, StateApproved, false},
		// self-transition rejected
		{StatePlanning, StatePlanning, false},
		// skipping a state rejected
		{StatePlanning, StateReviewing, false},
		{StateAwaitingPlanApproval, StateApproved, false},
		{StateAwaitingPlanApproval, StateReviewing, false},
		{StateImplementing, StateApproved, false},
		// terminal -> anything rejected
		{StateApproved, StateImplementing, false},
		{StateEscalated, StateImplementing, false},
		{StateInvalidated, StateImplementing, false},
		// backwards rejected
		{StateReviewing, StateImplementing, false},
		// correction_required -> approved rejected (must re-implement first)
		{StateCorrectionRequired, StateApproved, false},
		// new: awaiting_review_approval transitions
		{StateAwaitingReviewApproval, StateApproved, false},
		{StateAwaitingReviewApproval, StateCorrectionRequired, false},
		{StateImplementing, StateApproved, false},
		// implementing -> reviewing is allowed (direct path when checkpoint not required)
		{StateImplementing, StateReviewing, true},
		// from awaiting_review_approval backwards
		{StateReviewing, StateAwaitingReviewApproval, true},
	}
	for _, c := range cases {
		err := AllowedTransition(c.from, c.to)
		if c.ok && err != nil {
			t.Fatalf("%s -> %s: expected allowed, got %v", c.from, c.to, err)
		}
		if !c.ok && err == nil {
			t.Fatalf("%s -> %s: expected rejected, got nil", c.from, c.to)
		}
	}
}

func TestMaxCorrectionChangedLinesMatchesGentleAI(t *testing.T) {
	if MaxCorrectionChangedLines != 200 {
		t.Fatalf("expected MaxCorrectionChangedLines=200, got %d", MaxCorrectionChangedLines)
	}
}
