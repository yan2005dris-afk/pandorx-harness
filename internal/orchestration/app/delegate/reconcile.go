package delegate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// RunReconciliation is the observed result of reconciling one run.
type RunReconciliation struct {
	Run project.ExecutionRun
	// Changed reports that this call applied a CAS observation.
	Changed bool
	// PendingDispatch reports an authorized run without a Job: a crash
	// between acceptance and enqueue. A retry of the authorization dispatches
	// it; reconciliation never re-dispatches on its own (ADR 0040 D6).
	PendingDispatch bool
}

// Reconcile aligns one run with the durable state of its Job and attempts. It
// binds a Job already enqueued under the run key, projects the Job lifecycle
// onto the run with generation-fenced CAS transitions, and closes only on
// confirmed Job facts. A lost attempt is indeterminate, never success.
func (s *Service) Reconcile(ctx context.Context, runID string) (RunReconciliation, error) {
	if s == nil {
		return RunReconciliation{}, ErrServiceNotConfigured
	}
	return reconcile(ctx, s.config, runID)
}

func reconcile(ctx context.Context, cfg Config, runID string) (RunReconciliation, error) {
	if strings.TrimSpace(runID) == "" {
		return RunReconciliation{}, errors.New("delegate: reconcile needs a run id")
	}
	switch {
	case cfg.Runs == nil:
		return RunReconciliation{}, missingPort("delegate: the server has no execution run store")
	case cfg.Jobs == nil:
		return RunReconciliation{}, missingPort("delegate: the server has no job store for the run")
	}
	run, err := cfg.Runs.Get(ctx, runID)
	if err != nil {
		return RunReconciliation{}, fmt.Errorf("delegate: read the run %s: %w", runID, err)
	}
	if run.State.Terminal() {
		return RunReconciliation{Run: run}, nil
	}

	// A crash after enqueue and before AttachJob leaves an authorized run with
	// no bound Job. The Job key is derived from the run, so the durable row
	// proves the dispatch and can be bound without enqueueing another.
	changed := false
	if run.References.JobID == "" {
		job, err := cfg.Jobs.FindByIdempotencyKey(ctx, "run:"+run.ID)
		if errors.Is(err, delegate_jobs.ErrNotFound) {
			return RunReconciliation{Run: run, PendingDispatch: true}, nil
		}
		if err != nil {
			return RunReconciliation{}, fmt.Errorf("delegate: find the job of %s: %w", run.ID, err)
		}
		if _, err := cfg.Runs.AttachJob(ctx, run.ID, job.ID, run.Generation); err != nil {
			if !errors.Is(err, delegate_jobs.ErrRunGenerationConflict) {
				return RunReconciliation{}, err
			}
		} else {
			changed = true
		}
		// Re-read the winner: a concurrent reconciler may have bound first.
		if run, err = cfg.Runs.Get(ctx, run.ID); err != nil {
			return RunReconciliation{}, err
		}
	}
	if run.References.JobID == "" {
		return RunReconciliation{Run: run, PendingDispatch: true}, nil
	}

	job, err := cfg.Jobs.Get(ctx, run.References.JobID)
	switch {
	case errors.Is(err, delegate_jobs.ErrNotFound):
		job = nil // the bound Job vanished: reconcile never invents success
	case err != nil:
		return RunReconciliation{}, fmt.Errorf("delegate: read the job of %s: %w", run.ID, err)
	}

	var attempts []project.DelegateAttempt
	if job != nil {
		if query, ok := cfg.Jobs.(delegate_jobs.AttemptQueryRepository); ok {
			if attempts, err = query.ListAttempts(ctx, job.ID); err != nil {
				return RunReconciliation{}, fmt.Errorf("delegate: list the attempts of %s: %w", job.ID, err)
			}
		}
	}

	target, refs := run.Reconcile(project.RunReconcileFacts{Job: job, Attempts: attempts, Now: time.Now().UTC()})
	if target == run.State && refs == run.References {
		return RunReconciliation{Run: run, Changed: changed}, nil
	}
	if !run.State.CanTransitionTo(target) {
		return RunReconciliation{Run: run}, fmt.Errorf("delegate: run %s cannot move from %s to %s", run.ID, run.State, target)
	}
	observed, err := cfg.Runs.Record(ctx, run.ID, run.State, run.Generation, target, refs, time.Now().UTC())
	if errors.Is(err, delegate_jobs.ErrRunGenerationConflict) {
		// Another observer won the CAS; its observation is the durable one.
		observed, err = cfg.Runs.Get(ctx, run.ID)
		if err != nil {
			return RunReconciliation{}, err
		}
		return RunReconciliation{Run: observed, Changed: changed}, nil
	}
	if err != nil {
		return RunReconciliation{}, err
	}
	return RunReconciliation{Run: observed, Changed: true}, nil
}
