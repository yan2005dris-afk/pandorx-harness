package domain

import (
	"errors"
	"fmt"
)

// DelegateJobTransitionActor identifies the operation allowed to change a job state.
type DelegateJobTransitionActor string

const (
	DelegateJobActorEnqueue         DelegateJobTransitionActor = "enqueue"
	DelegateJobActorClaim           DelegateJobTransitionActor = "claim"
	DelegateJobActorWorkerLease     DelegateJobTransitionActor = "worker_lease"
	DelegateJobActorRetry           DelegateJobTransitionActor = "retry"
	DelegateJobActorAdminExpire     DelegateJobTransitionActor = "admin_expire"
	DelegateJobActorAdminResolve    DelegateJobTransitionActor = "admin_resolve"
	DelegateJobActorHumanAnswer     DelegateJobTransitionActor = "human_answer"
	DelegateJobActorChildCheckpoint DelegateJobTransitionActor = "child_checkpoint"
	DelegateJobActorHumanCancel     DelegateJobTransitionActor = "human_cancel"
	DelegateJobActorAdminReconcile  DelegateJobTransitionActor = "admin_reconcile"
)

// ErrInvalidDelegateJobTransition indicates a transition that the job lifecycle does not permit.
var ErrInvalidDelegateJobTransition = errors.New("invalid delegate job state transition")

// ValidateDelegateJobTransition checks the lifecycle policy for a state change.
// Lease validity, authorization at the call site, and atomicity remain enforced by the repository.
func ValidateDelegateJobTransition(from, to DelegateJobState, actor DelegateJobTransitionActor) error {
	valid := false
	switch actor {
	case DelegateJobActorEnqueue:
		valid = from == "" && to == DelegateJobQueued
	case DelegateJobActorClaim:
		valid = (from == DelegateJobQueued || from == DelegateJobRunning) && to == DelegateJobRunning
	case DelegateJobActorWorkerLease:
		valid = from == DelegateJobRunning && (to == DelegateJobDone || to == DelegateJobFailed ||
			to == DelegateJobExpired || to == DelegateJobSkipped || to == DelegateJobNeedsInput ||
			to == DelegateJobAwaitingReviewApproval) ||
			from == DelegateJobCancelling && to == DelegateJobCancelled
	case DelegateJobActorRetry:
		valid = from == DelegateJobRunning && to == DelegateJobQueued
	case DelegateJobActorHumanCancel:
		// Queued and paused Jobs have no live process to stop, so they close
		// directly as cancelled; a running Job first moves to cancelling so its
		// worker can confirm the managed process stopped.
		valid = (from == DelegateJobQueued && to == DelegateJobCancelled) ||
			(from == DelegateJobRunning && to == DelegateJobCancelling) ||
			((from == DelegateJobNeedsInput || from == DelegateJobAwaitingReviewApproval) && to == DelegateJobCancelled)
	case DelegateJobActorAdminExpire:
		valid = from == DelegateJobQueued && to == DelegateJobExpired
	case DelegateJobActorAdminResolve:
		valid = (from == DelegateJobNeedsInput || from == DelegateJobAwaitingReviewApproval) &&
			(to == DelegateJobDone || to == DelegateJobAwaitingReviewApproval)
	case DelegateJobActorAdminReconcile:
		// A job stuck in cancelling is only closed by the reconciliation:
		// cancelled when the attempt proves the stop, failed when a human
		// explicitly accepts that it cannot be confirmed.
		valid = from == DelegateJobCancelling && (to == DelegateJobCancelled || to == DelegateJobFailed)
	case DelegateJobActorHumanAnswer, DelegateJobActorChildCheckpoint:
		valid = from == DelegateJobNeedsInput && to == DelegateJobQueued
	}
	if !valid {
		return fmt.Errorf("%w: %q -> %q by %q", ErrInvalidDelegateJobTransition, from, to, actor)
	}
	return nil
}
