package workerpool

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// pipelineMode selects how the claim loop ends. Drain stops when the local
// queue is empty and nothing is in flight; Serve stops only when its claim
// context is canceled or the pipeline fails.
type pipelineMode int

const (
	drainPipeline pipelineMode = iota
	servePipeline
)

// admittedJob is one claimed Job together with the admission reservation taken
// before its claim. The executor that runs the Job owns release; a claimed Job
// is never dropped, even when shutdown starts while it is queued.
type admittedJob struct {
	job     *project.DelegateJob
	release func()
}

// jobPipeline is the bounded claim→execute stage of one Pool lifetime: a single
// claimer feeds a channel of capacity concurrency consumed by N executors.
//
// The claimer is the only in-process caller of Claim, so its housekeeping
// (ClaimScheduled, finalizeExpiredLeases, reconcileCancellingJobs,
// ExpireClaimed) is serialized by construction; SQLite CAS and
// lease_generation remain the cross-process authority.
//
// Backpressure is explicit: a slot is reserved before the claim and released
// by the executor, so at most concurrency Jobs are claimed and not finished; a
// full channel never discards a claimed Job.
//
// The claimer and the executors are one errgroup: a structural error cancels
// the group (the claimer stops and the admitted Jobs drain), while a runner
// error is recorded and never cancels a sibling.
type jobPipeline struct {
	pool      *Pool
	mode      pipelineMode
	claimCtx  context.Context
	runCtx    context.Context
	jobs      chan admittedJob
	slots     chan struct{}
	startedAt time.Time

	errMu      sync.Mutex
	runnerErrs []error
}

func newJobPipeline(pool *Pool, mode pipelineMode, claimCtx, runCtx context.Context) *jobPipeline {
	concurrency := pool.config.Concurrency
	return &jobPipeline{
		pool:      pool,
		mode:      mode,
		claimCtx:  claimCtx,
		runCtx:    runCtx,
		jobs:      make(chan admittedJob, concurrency),
		slots:     make(chan struct{}, concurrency),
		startedAt: time.Now(),
	}
}

// run starts the claimer and the executors as one errgroup, closes the writer
// once every worker and heartbeat has been joined, and reports the outcome.
// Drain reports ErrJobsFailed after the queue drained if any runner failed; a
// structural pipeline error is returned as-is.
func (pl *jobPipeline) run() error {
	group, groupCtx := errgroup.WithContext(pl.claimCtx)

	// The claimer owns the Job channel: it is the only producer and closes it
	// when it stops, so every executor ends after the last admitted Job.
	group.Go(func() error {
		defer close(pl.jobs)
		return pl.claim(groupCtx)
	})
	for i := 0; i < pl.pool.config.Concurrency; i++ {
		group.Go(pl.execute)
	}

	err := group.Wait()
	// The writer is the last worker resource: every executor (and therefore
	// every heartbeat it started) is joined before it, and the database is
	// closed by the caller after the pool returns.
	if pl.pool.config.CloseWriter != nil {
		pl.pool.config.CloseWriter()
	}
	if err != nil {
		return err
	}
	if pl.mode == drainPipeline && pl.failed() {
		return ErrJobsFailed
	}
	return nil
}

// execute is one executor: it runs admitted Jobs in series until the claimer
// closes the channel. A runner error is recorded, never returned: it must not
// cancel a sibling Job, and Drain reports it as ErrJobsFailed at the end.
func (pl *jobPipeline) execute() error {
	for admitted := range pl.jobs {
		pl.pool.notifyStarted(admitted.job)
		err := pl.pool.runner.Run(pl.runCtx, admitted.job, pl.pool.config.LeaseTTL)
		admitted.release()
		if err != nil {
			pl.recordRunnerError(err)
			pl.pool.notifyFailed(admitted.job, err)
		}
	}
	return nil
}

// claim is the single claimer loop. It reserves admission before every claim
// and transfers the reservation to the claim that wins. It returns an error
// only for a structural failure of the pipeline; emptiness, saturation and
// shutdown are normal ends.
func (pl *jobPipeline) claim(ctx context.Context) error {
	for {
		if ctx.Err() != nil {
			return nil
		}
		if !pl.reserve(ctx) {
			return nil
		}
		if err := pl.pool.admission.Acquire(ctx); err != nil {
			pl.releaseSlot()
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("worker: reserve admission: %w", err)
		}
		job, err := pl.pool.jobs.Claim(ctx, pl.pool.config.WorkerID(0), pl.pool.config.LeaseTTL)
		if err == nil && job != nil {
			// Deliberately not cancelable: a claim that won during shutdown is
			// delivered and executed, never abandoned.
			pl.jobs <- admittedJob{job: job, release: pl.releaseAdmission}
			continue
		}
		pl.releaseAdmission()
		if stop, fatal := pl.classifyClaim(ctx, err); stop {
			return fatal
		}
	}
}

// classifyClaim decides what one claim that returned no Job means. It reports
// whether the claimer stops and, when the stop is a structural failure, the
// error the errgroup must propagate.
//
// Emptiness, capacity saturation and shutdown end normally. Drain keeps its
// historical once-mode behavior: a claim error is observed, admitted Jobs
// finish and Drain returns nil. Serve treats a claim infrastructure error as
// structural: the group is canceled instead of retrying forever.
func (pl *jobPipeline) classifyClaim(ctx context.Context, err error) (stop bool, fatal error) {
	switch {
	case errors.Is(err, delegate_jobs.ErrCapacitySaturated):
		// Backpressure, not an empty queue: the work exists and this claimer
		// waits for a slot instead of spinning.
		return !wait(ctx, pl.retryInterval()), nil
	case err != nil && !errors.Is(err, delegate_jobs.ErrNoQueuedJob):
		if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return true, nil
		}
		pl.pool.notifyClaimError(err)
		if pl.mode == servePipeline {
			return true, fmt.Errorf("worker: claim job: %w", err)
		}
		return true, nil
	default:
		if pl.mode == servePipeline {
			return !wait(ctx, pl.pool.config.PollInterval), nil
		}
		// An admitted sibling may enqueue work, or the queue may still be
		// starting: keep the startup grace before declaring the drain done.
		if len(pl.slots) > 0 || time.Since(pl.startedAt) < pl.pool.config.OnceStartupGrace {
			return !wait(ctx, pl.pool.config.OnceRetry), nil
		}
		return true, nil
	}
}

// reserve takes one pipeline slot, blocking while concurrency Jobs are already
// admitted. It is the backpressure valve: the claimer cannot claim past it.
func (pl *jobPipeline) reserve(ctx context.Context) bool {
	select {
	case pl.slots <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (pl *jobPipeline) releaseSlot() { <-pl.slots }

// releaseAdmission returns the admission reservation and the pipeline slot of
// one admitted Job. The executor calls it exactly once per admitted Job.
func (pl *jobPipeline) releaseAdmission() {
	pl.pool.admission.Release()
	pl.releaseSlot()
}

// recordRunnerError accumulates one runner failure without canceling siblings.
func (pl *jobPipeline) recordRunnerError(err error) {
	pl.errMu.Lock()
	pl.runnerErrs = append(pl.runnerErrs, err)
	pl.errMu.Unlock()
}

func (pl *jobPipeline) failed() bool {
	pl.errMu.Lock()
	defer pl.errMu.Unlock()
	return len(pl.runnerErrs) > 0
}

func (pl *jobPipeline) retryInterval() time.Duration {
	if pl.mode == drainPipeline {
		return pl.pool.config.OnceRetry
	}
	return pl.pool.config.PollInterval
}
