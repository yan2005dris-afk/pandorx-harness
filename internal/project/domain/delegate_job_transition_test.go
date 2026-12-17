package domain

import (
	"errors"
	"testing"
)

func TestValidateDelegateJobTransition(t *testing.T) {
	tests := []struct {
		name  string
		from  DelegateJobState
		to    DelegateJobState
		actor DelegateJobTransitionActor
		valid bool
	}{
		{name: "enqueue", to: DelegateJobQueued, actor: DelegateJobActorEnqueue, valid: true},
		{name: "claim queued", from: DelegateJobQueued, to: DelegateJobRunning, actor: DelegateJobActorClaim, valid: true},
		{name: "recover running", from: DelegateJobRunning, to: DelegateJobRunning, actor: DelegateJobActorClaim, valid: true},
		{name: "complete", from: DelegateJobRunning, to: DelegateJobDone, actor: DelegateJobActorWorkerLease, valid: true},
		{name: "request cancellation", from: DelegateJobRunning, to: DelegateJobCancelling, actor: DelegateJobActorHumanCancel, valid: true},
		{name: "cancel queued", from: DelegateJobQueued, to: DelegateJobCancelled, actor: DelegateJobActorHumanCancel, valid: true},
		{name: "cancel paused input", from: DelegateJobNeedsInput, to: DelegateJobCancelled, actor: DelegateJobActorHumanCancel, valid: true},
		{name: "cancel paused review", from: DelegateJobAwaitingReviewApproval, to: DelegateJobCancelled, actor: DelegateJobActorHumanCancel, valid: true},
		{name: "human cancel running to cancelled", from: DelegateJobRunning, to: DelegateJobCancelled, actor: DelegateJobActorHumanCancel},
		{name: "confirm cancellation", from: DelegateJobCancelling, to: DelegateJobCancelled, actor: DelegateJobActorWorkerLease, valid: true},
		{name: "reconcile cancelled from attempt", from: DelegateJobCancelling, to: DelegateJobCancelled, actor: DelegateJobActorAdminReconcile, valid: true},
		{name: "reconcile indeterminate cancellation", from: DelegateJobCancelling, to: DelegateJobFailed, actor: DelegateJobActorAdminReconcile, valid: true},
		{name: "reconcile running job", from: DelegateJobRunning, to: DelegateJobCancelled, actor: DelegateJobActorAdminReconcile},
		{name: "fail", from: DelegateJobRunning, to: DelegateJobFailed, actor: DelegateJobActorWorkerLease, valid: true},
		{name: "expire claimed", from: DelegateJobRunning, to: DelegateJobExpired, actor: DelegateJobActorWorkerLease, valid: true},
		{name: "skip", from: DelegateJobRunning, to: DelegateJobSkipped, actor: DelegateJobActorWorkerLease, valid: true},
		{name: "pause for input", from: DelegateJobRunning, to: DelegateJobNeedsInput, actor: DelegateJobActorWorkerLease, valid: true},
		{name: "pause for review", from: DelegateJobRunning, to: DelegateJobAwaitingReviewApproval, actor: DelegateJobActorWorkerLease, valid: true},
		{name: "administrative expiry", from: DelegateJobQueued, to: DelegateJobExpired, actor: DelegateJobActorAdminExpire, valid: true},
		{name: "human answer", from: DelegateJobNeedsInput, to: DelegateJobQueued, actor: DelegateJobActorHumanAnswer, valid: true},
		{name: "child checkpoint answer", from: DelegateJobNeedsInput, to: DelegateJobQueued, actor: DelegateJobActorChildCheckpoint, valid: true},
		{name: "resolve input", from: DelegateJobNeedsInput, to: DelegateJobDone, actor: DelegateJobActorAdminResolve, valid: true},
		{name: "resolve review", from: DelegateJobAwaitingReviewApproval, to: DelegateJobDone, actor: DelegateJobActorAdminResolve, valid: true},
		{name: "return to review", from: DelegateJobNeedsInput, to: DelegateJobAwaitingReviewApproval, actor: DelegateJobActorAdminResolve, valid: true},
		{name: "remain in review", from: DelegateJobAwaitingReviewApproval, to: DelegateJobAwaitingReviewApproval, actor: DelegateJobActorAdminResolve, valid: true},
		{name: "enqueue terminal state", to: DelegateJobDone, actor: DelegateJobActorEnqueue},
		{name: "claim from terminal", from: DelegateJobDone, to: DelegateJobRunning, actor: DelegateJobActorClaim},
		{name: "worker skips terminal", from: DelegateJobDone, to: DelegateJobSkipped, actor: DelegateJobActorWorkerLease},
		{name: "admin expires running", from: DelegateJobRunning, to: DelegateJobExpired, actor: DelegateJobActorAdminExpire},
		{name: "human resumes review", from: DelegateJobAwaitingReviewApproval, to: DelegateJobQueued, actor: DelegateJobActorHumanAnswer},
		{name: "admin resolves running", from: DelegateJobRunning, to: DelegateJobDone, actor: DelegateJobActorAdminResolve},
		{name: "unknown actor", from: DelegateJobQueued, to: DelegateJobRunning, actor: "unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateDelegateJobTransition(tt.from, tt.to, tt.actor)
			if tt.valid && err != nil {
				t.Fatalf("ValidateDelegateJobTransition() error = %v", err)
			}
			if !tt.valid && !errors.Is(err, ErrInvalidDelegateJobTransition) {
				t.Fatalf("ValidateDelegateJobTransition() error = %v, want ErrInvalidDelegateJobTransition", err)
			}
		})
	}
}
