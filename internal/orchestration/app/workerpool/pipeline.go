package workerpool

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// pipelineMode selects how the claim loop ends. Drain stops when the local
// queue is empty and nothing is in flight; Serve stops only when its claim
// context is canceled.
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
type jobPipeline struct {
	pool      *Pool
	mode      pipelineMode
	claimCtx  context.Context
	runCtx    context.Context
	jobs      chan admittedJob
	slots     chan struct{}
	startedAt time.Time
	failed    atomic.Bool
	executors sync.WaitGroup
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

// run starts the executors, claims until the claim loop ends, closes the Job
// channel once no claim can be admitted, and joins every executor. Drain
// reports ErrJobsFailed after the queue drained if any runner failed.
func (pl *jobPipeline) run() error {
	for i := 0; i < pl.pool.config.Concurrency; i++ {
		pl.executors.Add(1)
		go pl.execute()
	}
	pl.claim()
	close(pl.jobs)
	pl.executors.Wait()
	if pl.mode == drainPipeline && pl.failed.Load() {
		return ErrJobsFailed
	}
	return nil
}

// execute is one executor: it runs admitted Jobs in series until the claimer
// closes the channel. A runner error is reported but never cancels a sibling.
func (pl *jobPipeline) execute() {
	defer pl.executors.Done()
	for admitted := range pl.jobs {
		pl.pool.notifyStarted(admitted.job)
		err := pl.pool.runner.Run(pl.runCtx, admitted.job, pl.pool.config.LeaseTTL)
		admitted.release()
		if err != nil {
			pl.failed.Store(true)
			pl.pool.notifyFailed(admitted.job, err)
		}
	}
}

// claim is the single claimer loop. It reserves admission before every claim
// and transfers the reservation to the claim that wins.
func (pl *jobPipeline) claim() {
	for {
		if pl.claimCtx.Err() != nil {
			return
		}
		if !pl.reserve() {
			return
		}
		if err := pl.pool.admission.Acquire(pl.claimCtx); err != nil {
			pl.releaseSlot()
			return
		}
		job, err := pl.pool.jobs.Claim(pl.claimCtx, pl.pool.config.WorkerID(0), pl.pool.config.LeaseTTL)
		if err == nil && job != nil {
			// Deliberately not cancelable: a claim that won during shutdown is
			// delivered and executed, never abandoned.
			pl.jobs <- admittedJob{job: job, release: pl.releaseAdmission}
			continue
		}
		pl.releaseAdmission()
		if !pl.claimFailed(err) {
			return
		}
	}
}

// claimFailed handles one claim that returned no Job and reports whether the
// claimer keeps going.
func (pl *jobPipeline) claimFailed(err error) bool {
	switch {
	case errors.Is(err, delegate_jobs.ErrCapacitySaturated):
		// Backpressure, not an empty queue: the work exists and this claimer
		// waits for a slot instead of spinning.
		return wait(pl.claimCtx, pl.retryInterval())
	case err != nil && !errors.Is(err, delegate_jobs.ErrNoQueuedJob):
		if pl.claimCtx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return false
		}
		pl.pool.notifyClaimError(err)
		if pl.mode == drainPipeline {
			// once mode keeps its historical behavior: the claim error is
			// observed, running Jobs finish, and Drain returns nil.
			return false
		}
		return wait(pl.claimCtx, pl.retryInterval())
	default:
		if pl.mode == servePipeline {
			return wait(pl.claimCtx, pl.pool.config.PollInterval)
		}
		// An admitted sibling may enqueue work, or the queue may still be
		// starting: keep the startup grace before declaring the drain done.
		if len(pl.slots) > 0 || time.Since(pl.startedAt) < pl.pool.config.OnceStartupGrace {
			return wait(pl.claimCtx, pl.pool.config.OnceRetry)
		}
		return false
	}
}

// reserve takes one pipeline slot, blocking while concurrency Jobs are already
// admitted. It is the backpressure valve: the claimer cannot claim past it.
func (pl *jobPipeline) reserve() bool {
	select {
	case pl.slots <- struct{}{}:
		return true
	case <-pl.claimCtx.Done():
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

func (pl *jobPipeline) retryInterval() time.Duration {
	if pl.mode == drainPipeline {
		return pl.pool.config.OnceRetry
	}
	return pl.pool.config.PollInterval
}
