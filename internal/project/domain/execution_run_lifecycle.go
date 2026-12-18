package domain

import (
	"strings"
	"time"
)

// Terminal reports whether no later observation can change the run. A terminal
// run is never reopened by reconciliation (ADR 0040 D7).
func (s RunState) Terminal() bool {
	switch s {
	case RunStateSucceeded, RunStateFailed, RunStateCancelled, RunStateExpired, RunStateIndeterminate:
		return true
	}
	return false
}

// CanTransitionTo reports whether a run may move from s to to. An active run
// may pause, resume or close as any terminal state; a terminal run keeps its
// state (repeating it is a verified no-op).
func (s RunState) CanTransitionTo(to RunState) bool {
	if s == to {
		return true
	}
	if s.Terminal() || !to.Valid() {
		return false
	}
	switch s {
	case RunStateAuthorized:
		return to == RunStateDispatched || to == RunStateCancelled || to == RunStateExpired
	case RunStateDispatched, RunStateRunning, RunStatePaused:
		return to == RunStateRunning || to == RunStatePaused || to.Terminal()
	}
	return false
}

// RunReconcileFacts are the durable facts reconciliation reads for one run:
// its Job (nil when the bound row no longer exists), the attempts recorded for
// that Job and the observation time.
type RunReconcileFacts struct {
	Job      *DelegateJob
	Attempts []DelegateAttempt
	Now      time.Time
}

// LatestAttempt returns the attempt of the highest lease generation, or nil.
func (f RunReconcileFacts) LatestAttempt() *DelegateAttempt {
	var latest *DelegateAttempt
	for i := range f.Attempts {
		attempt := &f.Attempts[i]
		if latest == nil || attempt.LeaseGeneration >= latest.LeaseGeneration {
			latest = attempt
		}
	}
	return latest
}

// Reconcile derives the run state and references from the durable facts of its
// Job and attempts. It never invents success: a bound Job that vanished or an
// attempt whose outcome is unknown becomes indeterminate (ADR 0040 D7/D8).
func (r ExecutionRun) Reconcile(facts RunReconcileFacts) (RunState, RunReferences) {
	refs := r.References
	if r.State.Terminal() {
		return r.State, refs
	}
	job := facts.Job
	if job == nil {
		if refs.JobID == "" {
			return r.State, refs
		}
		return RunStateIndeterminate, refs
	}
	refs.JobID = job.ID
	keep(job.LineageID, &refs.LineageID)
	keep(job.StepID, &refs.StepID)
	if latest := facts.LatestAttempt(); latest != nil {
		keep(latest.ID, &refs.AttemptID)
		keep(latest.LineageID, &refs.LineageID)
		keep(latest.StepID, &refs.StepID)
	}
	target := reconcileRunState(r.State, job, facts.LatestAttempt(), facts.Now)
	if !r.State.CanTransitionTo(target) {
		return r.State, refs
	}
	return target, refs
}

// keep stores a confirmed fact without erasing an earlier one.
func keep(value string, into *string) {
	if value != "" {
		*into = value
	}
}

// reconcileRunState projects the Job lifecycle onto the run. It is deliberately
// conservative: only confirmed Job facts close a run, and a claim that is no
// longer owned is indeterminate rather than failed or successful.
func reconcileRunState(current RunState, job *DelegateJob, latest *DelegateAttempt, now time.Time) RunState {
	switch DelegateJobState(job.State) {
	case DelegateJobQueued:
		switch current {
		case RunStateAuthorized:
			return RunStateDispatched
		case RunStatePaused:
			return RunStateRunning
		}
		return current
	case DelegateJobRunning:
		if job.LeaseExpiresAt.After(now) {
			return RunStateRunning
		}
		return RunStateIndeterminate
	case DelegateJobCancelling:
		return current
	case DelegateJobNeedsInput, DelegateJobAwaitingReviewApproval:
		return RunStatePaused
	case DelegateJobDone:
		return RunStateSucceeded
	case DelegateJobFailed:
		if attemptIndeterminate(job, latest) {
			return RunStateIndeterminate
		}
		return RunStateFailed
	case DelegateJobCancelled, DelegateJobSkipped:
		return RunStateCancelled
	case DelegateJobExpired:
		return RunStateExpired
	}
	return current
}

// attemptIndeterminate reports whether the failed Job's outcome is unknown:
// the provider may have run without a record of what it did.
func attemptIndeterminate(job *DelegateJob, latest *DelegateAttempt) bool {
	if strings.Contains(job.ResultCode, "indeterminate") {
		return true
	}
	return latest != nil && (latest.State == DelegateAttemptLeaseLost || strings.Contains(latest.ResultCode, "indeterminate"))
}
