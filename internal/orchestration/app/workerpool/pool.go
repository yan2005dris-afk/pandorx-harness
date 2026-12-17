// Package workerpool coordinates job claims, admission and execution for a
// process-local worker pool. It deliberately leaves job execution policy to
// the injected runner.
package workerpool

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// Claimer obtains the next job and its lease for one worker slot.
type Claimer interface {
	Claim(context.Context, string, time.Duration) (*project.DelegateJob, error)
}

// Admission reserves and releases a process-local worker slot.
type Admission interface {
	Acquire(context.Context) error
	Release()
}

// Runner executes a claimed job. Lease heartbeat, checkpoint and result
// publication remain the runner's responsibility.
type Runner interface {
	Run(context.Context, *project.DelegateJob, time.Duration) error
}

// ErrJobsFailed reports that Drain completed its queue but one or more jobs
// failed during execution.
var ErrJobsFailed = errors.New("worker: some jobs failed")

// ErrDrainDeadlineExceeded reports that graceful drain required cancellation
// of active runners after the configured grace period.
var ErrDrainDeadlineExceeded = errors.New("worker: shutdown grace period expired")

// RunnerFunc adapts a function to Runner.
type RunnerFunc func(context.Context, *project.DelegateJob, time.Duration) error

func (f RunnerFunc) Run(ctx context.Context, job *project.DelegateJob, leaseTTL time.Duration) error {
	return f(ctx, job, leaseTTL)
}

// Observer receives best-effort lifecycle notifications from pool workers.
type Observer struct {
	ClaimError func(error)
	Started    func(*project.DelegateJob)
	Failed     func(*project.DelegateJob, error)
	PoolStart  func()
	PoolStop   func()
}

// Config describes the process-local pool. The polling fields are exposed so
// tests can exercise idle and cancellation paths without long sleeps.
type Config struct {
	Concurrency      int
	LeaseTTL         time.Duration
	WorkerID         func(index int) string
	OnceRetry        time.Duration
	OnceStartupGrace time.Duration
	PollInterval     time.Duration
}

// Pool runs claimed jobs through a shared runner contract at any concurrency.
type Pool struct {
	config    Config
	jobs      Claimer
	admission Admission
	runner    Runner
	observer  Observer
}

// New creates a worker pool with defaults matching the current CLI loops.
func New(config Config, jobs Claimer, admission Admission, runner Runner, observer Observer) *Pool {
	if config.Concurrency < 1 {
		config.Concurrency = 1
	}
	if config.WorkerID == nil {
		config.WorkerID = func(index int) string { return fmt.Sprintf("worker-%d", index) }
	}
	if config.OnceRetry <= 0 {
		config.OnceRetry = 50 * time.Millisecond
	}
	if config.OnceStartupGrace <= 0 {
		config.OnceStartupGrace = 150 * time.Millisecond
	}
	if config.PollInterval <= 0 {
		config.PollInterval = 500 * time.Millisecond
	}
	return &Pool{config: config, jobs: jobs, admission: admission, runner: runner, observer: observer}
}

// Drain claims and executes work until the queue is empty and all pool workers
// are idle. A runner failure is reported after the queue has been drained.
func (p *Pool) Drain(ctx context.Context) error {
	var mu sync.Mutex
	var failed bool
	var activeWorkers int
	var wg sync.WaitGroup
	startedAt := time.Now()

	for i := 0; i < p.config.Concurrency; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			workerID := p.config.WorkerID(index)
			for {
				if ctx.Err() != nil {
					return
				}
				if p.admission.Acquire(ctx) != nil {
					return
				}

				// Count the claim in flight so a sibling that sees an empty queue
				// does not end the drain before this claim resolves.
				mu.Lock()
				activeWorkers++
				mu.Unlock()
				job, err := p.jobs.Claim(ctx, workerID, p.config.LeaseTTL)
				if err != nil || job == nil {
					p.admission.Release()
					mu.Lock()
					activeWorkers--
					active := activeWorkers
					mu.Unlock()
					// Capacity saturation is backpressure, not an empty queue:
					// the work is there and this worker waits for a slot.
					if errors.Is(err, delegate_jobs.ErrCapacitySaturated) {
						if !wait(ctx, p.config.OnceRetry) {
							return
						}
						continue
					}
					if err != nil && !errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
						p.notifyClaimError(err)
						return
					}
					if active > 0 || time.Since(startedAt) < p.config.OnceStartupGrace {
						if !wait(ctx, p.config.OnceRetry) {
							return
						}
						continue
					}
					return
				}

				p.notifyStarted(job)
				runErr := p.runner.Run(ctx, job, p.config.LeaseTTL)
				p.admission.Release()
				mu.Lock()
				activeWorkers--
				if runErr != nil {
					failed = true
				}
				mu.Unlock()
				if runErr != nil {
					p.notifyFailed(job, runErr)
				}
			}
		}(i)
	}

	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if failed {
		return ErrJobsFailed
	}
	return nil
}

// Serve continuously claims and executes jobs until ctx is cancelled. Claim
// and runner failures are observed but do not stop the polling workers.
func (p *Pool) Serve(ctx context.Context) error {
	done := p.startServe(ctx, ctx)
	<-ctx.Done()
	<-done
	return ctx.Err()
}

// ServeGracefully stops this process's claim loops when ctx is cancelled,
// allows active runners to finish during grace, then cancels their shared
// execution context and waits for their cleanup. It does not coordinate other
// worker processes. A runner that does not respond to cancellation can extend
// the wait beyond grace; this method never reports success while it is active.
func (p *Pool) ServeGracefully(ctx context.Context, grace time.Duration) error {
	if grace <= 0 {
		return errors.New("worker: shutdown grace period must be positive")
	}

	runCtx, cancelRuns := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelRuns()
	claimCtx, cancelClaims := context.WithCancel(ctx)
	defer cancelClaims()

	done := p.startServe(claimCtx, runCtx)
	<-ctx.Done()
	cancelClaims()

	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-done:
		return nil
	case <-timer.C:
		// Prefer a drain that completed at the deadline over canceling a runner
		// whose completion notification is already available.
		select {
		case <-done:
			return nil
		default:
		}
		cancelRuns()
		<-done
		return fmt.Errorf("%w after %s", ErrDrainDeadlineExceeded, grace)
	}
}

func (p *Pool) startServe(claimCtx, runCtx context.Context) <-chan struct{} {
	if p.observer.PoolStart != nil {
		p.observer.PoolStart()
	}

	var wg sync.WaitGroup
	for i := 0; i < p.config.Concurrency; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			workerID := p.config.WorkerID(index)
			for {
				if claimCtx.Err() != nil {
					return
				}
				if p.admission.Acquire(claimCtx) != nil {
					return
				}
				job, err := p.jobs.Claim(claimCtx, workerID, p.config.LeaseTTL)
				if err != nil || job == nil {
					p.admission.Release()
					if err != nil && !errors.Is(err, delegate_jobs.ErrNoQueuedJob) &&
						!errors.Is(err, delegate_jobs.ErrCapacitySaturated) &&
						!errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
						p.notifyClaimError(err)
					}
					if !wait(claimCtx, p.config.PollInterval) {
						return
					}
					continue
				}
				p.notifyStarted(job)
				err = p.runner.Run(runCtx, job, p.config.LeaseTTL)
				p.admission.Release()
				if err != nil {
					p.notifyFailed(job, err)
				}
			}
		}(i)
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		if p.observer.PoolStop != nil {
			p.observer.PoolStop()
		}
		close(done)
	}()
	return done
}

func (p *Pool) notifyClaimError(err error) {
	if p.observer.ClaimError != nil {
		p.observer.ClaimError(err)
	}
}

func (p *Pool) notifyStarted(job *project.DelegateJob) {
	if p.observer.Started != nil {
		p.observer.Started(job)
	}
}

func (p *Pool) notifyFailed(job *project.DelegateJob, err error) {
	if p.observer.Failed != nil {
		p.observer.Failed(job, err)
	}
}

func wait(ctx context.Context, interval time.Duration) bool {
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
