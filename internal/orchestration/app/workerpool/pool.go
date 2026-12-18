// Package workerpool coordinates job claims, admission and execution for a
// process-local worker pool. It deliberately leaves job execution policy to
// the injected runner.
package workerpool

import (
	"context"
	"errors"
	"fmt"
	"time"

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

// ErrShutdownForced reports that a second shutdown request canceled active
// runs before the grace period expired. It is a non-success outcome like
// ErrDrainDeadlineExceeded, but every owned goroutine was still joined and
// cleanup completed: the A31.2 contract never reports a clean drain here.
var ErrShutdownForced = errors.New("worker: shutdown forced by a second signal")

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
	// CloseWriter, when set, runs after every executor and heartbeat has been
	// joined and before the pool returns. The worker uses it to close the
	// process Job-state writer so the database is closed last.
	CloseWriter func()
	// ForceShutdown, when set and done, ends the grace period early: active
	// runs are canceled immediately. The worker wires the second shutdown
	// signal here. The pool still joins every runner and heartbeat before it
	// returns.
	ForceShutdown context.Context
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
	return newJobPipeline(p, drainPipeline, ctx, ctx).run()
}

// Serve continuously claims and executes jobs until ctx is cancelled. A
// runner failure is observed without stopping the polling workers; a
// structural pipeline error ends the group and is returned.
func (p *Pool) Serve(ctx context.Context) error {
	err := <-p.startServe(ctx, ctx)
	if err != nil {
		return err
	}
	return ctx.Err()
}

// ServeGracefully stops this process's claim loops when ctx is cancelled,
// allows active runners to finish during grace, then cancels their shared
// execution context and waits for their cleanup. A ForceShutdown context ends
// the grace early and cancels active runs immediately. It does not coordinate
// other worker processes. A runner that does not respond to cancellation can
// extend the wait beyond grace; this method never reports success while it is
// active.
func (p *Pool) ServeGracefully(ctx context.Context, grace time.Duration) error {
	if grace <= 0 {
		return errors.New("worker: shutdown grace period must be positive")
	}

	runCtx, cancelRuns := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelRuns()
	claimCtx, cancelClaims := context.WithCancel(ctx)
	defer cancelClaims()

	done := p.startServe(claimCtx, runCtx)
	select {
	case <-ctx.Done():
	case err := <-done:
		// The pipeline ended before shutdown was requested: there is no drain
		// to grace, and a structural error must not be hidden.
		return err
	}
	cancelClaims()

	var forced <-chan struct{}
	if p.config.ForceShutdown != nil {
		forced = p.config.ForceShutdown.Done()
	}
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-forced:
		// A second shutdown request: cancel active runs now instead of
		// waiting for the grace to expire. A drain that completed concurrently
		// is still reported as clean.
		select {
		case err := <-done:
			return err
		default:
		}
		cancelRuns()
		<-done
		return ErrShutdownForced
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

func (p *Pool) startServe(claimCtx, runCtx context.Context) <-chan error {
	if p.observer.PoolStart != nil {
		p.observer.PoolStart()
	}

	done := make(chan error, 1)
	go func() {
		err := newJobPipeline(p, servePipeline, claimCtx, runCtx).run()
		if p.observer.PoolStop != nil {
			p.observer.PoolStop()
		}
		done <- err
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
