package workerpool

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

type testClaimer struct {
	mu      sync.Mutex
	jobs    []*project.DelegateJob
	errOnce error
	claims  int
	claimCh chan struct{}
}

func (c *testClaimer) Claim(_ context.Context, _ string, _ time.Duration) (*project.DelegateJob, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.claims++
	if c.claimCh != nil {
		select {
		case c.claimCh <- struct{}{}:
		default:
		}
	}
	if c.errOnce != nil {
		err := c.errOnce
		c.errOnce = nil
		return nil, err
	}
	if len(c.jobs) == 0 {
		return nil, delegate_jobs.ErrNoQueuedJob
	}
	job := c.jobs[0]
	c.jobs = c.jobs[1:]
	return job, nil
}

func (c *testClaimer) remaining() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.jobs)
}

func (c *testClaimer) claimCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.claims
}

type testAdmission struct {
	mu      sync.Mutex
	running int
	max     int
}

func (a *testAdmission) Acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	a.mu.Lock()
	a.running++
	if a.running > a.max {
		a.max = a.running
	}
	a.mu.Unlock()
	return nil
}

func (a *testAdmission) Release() {
	a.mu.Lock()
	a.running--
	a.mu.Unlock()
}

func (a *testAdmission) counts() (running, max int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.running, a.max
}

func TestDrainUsesOneRunnerContractAtConcurrencyOneAndN(t *testing.T) {
	for _, concurrency := range []int{1, 3} {
		t.Run(fmt.Sprintf("concurrency_%d", concurrency), func(t *testing.T) {
			jobCount := concurrency + 2
			jobs := make([]*project.DelegateJob, jobCount)
			for i := range jobs {
				jobs[i] = &project.DelegateJob{ID: fmt.Sprintf("job-%d", i)}
			}
			claimer := &testClaimer{jobs: jobs}
			admission := &testAdmission{}
			started := make(chan struct{}, jobCount)
			release := make(chan struct{})
			var once sync.Once
			t.Cleanup(func() { once.Do(func() { close(release) }) })
			var mu sync.Mutex
			active, maxActive := 0, 0
			runner := RunnerFunc(func(ctx context.Context, job *project.DelegateJob, leaseTTL time.Duration) error {
				if leaseTTL != time.Minute {
					t.Errorf("lease TTL = %s, want 1m", leaseTTL)
				}
				if job == nil {
					t.Error("runner received nil job")
				}
				mu.Lock()
				active++
				if active > maxActive {
					maxActive = active
				}
				mu.Unlock()
				started <- struct{}{}
				select {
				case <-release:
				case <-ctx.Done():
					return ctx.Err()
				}
				mu.Lock()
				active--
				mu.Unlock()
				return nil
			})
			pool := New(Config{Concurrency: concurrency, LeaseTTL: time.Minute}, claimer, admission, runner, Observer{})
			done := make(chan error, 1)
			go func() { done <- pool.Drain(context.Background()) }()

			for i := 0; i < concurrency; i++ {
				select {
				case <-started:
				case <-time.After(2 * time.Second):
					t.Fatalf("only %d runner calls started at concurrency %d", i, concurrency)
				}
			}
			if got := claimer.remaining(); got != jobCount-concurrency {
				t.Fatalf("queued jobs while saturated = %d, want %d", got, jobCount-concurrency)
			}
			mu.Lock()
			gotMax := maxActive
			mu.Unlock()
			if gotMax != concurrency {
				t.Fatalf("maximum runner concurrency = %d, want %d", gotMax, concurrency)
			}
			once.Do(func() { close(release) })
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("Drain: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("Drain did not finish")
			}
			if running, _ := admission.counts(); running != 0 {
				t.Fatalf("admission reservations left after drain = %d", running)
			}
			if remaining := claimer.remaining(); remaining != 0 {
				t.Fatalf("queued jobs after drain = %d, want 0", remaining)
			}
		})
	}
}

func TestDrainReleasesAdmissionAfterClaimAndRunnerErrors(t *testing.T) {
	t.Run("claim error", func(t *testing.T) {
		admission := &testAdmission{}
		var observed error
		pool := New(Config{Concurrency: 1}, &testClaimer{errOnce: errors.New("database unavailable")}, admission, RunnerFunc(func(context.Context, *project.DelegateJob, time.Duration) error {
			t.Fatal("runner called after claim failure")
			return nil
		}), Observer{ClaimError: func(err error) { observed = err }})
		if err := pool.Drain(context.Background()); err != nil {
			t.Fatalf("Drain returned %v, want current once-mode claim-error behavior (nil)", err)
		}
		if observed == nil || observed.Error() != "database unavailable" {
			t.Fatalf("claim error observed = %v", observed)
		}
		if running, _ := admission.counts(); running != 0 {
			t.Fatalf("admission reservations left after claim error = %d", running)
		}
	})

	t.Run("runner error", func(t *testing.T) {
		admission := &testAdmission{}
		pool := New(Config{Concurrency: 1}, &testClaimer{jobs: []*project.DelegateJob{{ID: "job-fails"}}}, admission, RunnerFunc(func(context.Context, *project.DelegateJob, time.Duration) error {
			return errors.New("runner failed")
		}), Observer{})
		if err := pool.Drain(context.Background()); !errors.Is(err, ErrJobsFailed) {
			t.Fatalf("Drain error = %v, want ErrJobsFailed", err)
		}
		if running, _ := admission.counts(); running != 0 {
			t.Fatalf("admission reservations left after runner error = %d", running)
		}
	})
}

func TestServePollsUntilCancellationAndReleasesAdmission(t *testing.T) {
	claimer := &testClaimer{claimCh: make(chan struct{}, 1)}
	admission := &testAdmission{}
	pool := New(Config{Concurrency: 2, PollInterval: time.Millisecond}, claimer, admission, RunnerFunc(func(context.Context, *project.DelegateJob, time.Duration) error {
		t.Fatal("runner called with an empty queue")
		return nil
	}), Observer{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.Serve(ctx) }()
	select {
	case <-claimer.claimCh:
	case <-time.After(2 * time.Second):
		t.Fatal("continuous pool did not poll the claimer")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Serve error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("continuous pool did not stop after cancellation")
	}
	if running, _ := admission.counts(); running != 0 {
		t.Fatalf("admission reservations left after Serve = %d", running)
	}
}

func TestServeContinuesAfterRunnerFailure(t *testing.T) {
	claimer := &testClaimer{jobs: []*project.DelegateJob{{ID: "job-fails"}}}
	admission := &testAdmission{}
	failed := make(chan struct{}, 1)
	pool := New(Config{Concurrency: 1, PollInterval: time.Millisecond}, claimer, admission, RunnerFunc(func(context.Context, *project.DelegateJob, time.Duration) error {
		return errors.New("runner failed")
	}), Observer{Failed: func(*project.DelegateJob, error) { failed <- struct{}{} }})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.Serve(ctx) }()
	select {
	case <-failed:
	case <-time.After(2 * time.Second):
		t.Fatal("continuous pool did not report runner failure")
	}
	deadline := time.Now().Add(2 * time.Second)
	for claimer.claimCount() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if claims := claimer.claimCount(); claims < 2 {
		t.Fatalf("continuous pool stopped after runner failure; claims = %d", claims)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Serve error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("continuous pool did not stop after cancellation")
	}
	if running, _ := admission.counts(); running != 0 {
		t.Fatalf("admission reservations left after Serve = %d", running)
	}
}

func TestServeGracefullyStopsLocalClaimsAndLetsActiveRunnersFinish(t *testing.T) {
	for _, concurrency := range []int{1, 3} {
		t.Run(fmt.Sprintf("concurrency_%d", concurrency), func(t *testing.T) {
			jobs := make([]*project.DelegateJob, concurrency*2)
			for i := range jobs {
				jobs[i] = &project.DelegateJob{ID: fmt.Sprintf("job-%d", i)}
			}
			claimer := &testClaimer{jobs: jobs}
			admission := &testAdmission{}
			started := make(chan context.Context, concurrency)
			release := make(chan struct{})
			pool := New(Config{Concurrency: concurrency, PollInterval: time.Millisecond}, claimer, admission, RunnerFunc(func(ctx context.Context, _ *project.DelegateJob, _ time.Duration) error {
				started <- ctx
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}), Observer{})
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan error, 1)
			go func() { done <- pool.ServeGracefully(ctx, time.Second) }()

			runnerContexts := make([]context.Context, 0, concurrency)
			for i := 0; i < concurrency; i++ {
				select {
				case runnerCtx := <-started:
					runnerContexts = append(runnerContexts, runnerCtx)
				case <-time.After(2 * time.Second):
					cancel()
					close(release)
					t.Fatalf("only %d runners started", i)
				}
			}
			cancel()
			for _, runnerCtx := range runnerContexts {
				if runnerCtx.Err() != nil {
					close(release)
					t.Fatalf("active runner was canceled before grace expired: %v", runnerCtx.Err())
				}
			}
			time.Sleep(10 * time.Millisecond)
			if got := claimer.claimCount(); got != concurrency {
				close(release)
				t.Fatalf("claims after drain barrier = %d, want %d", got, concurrency)
			}
			close(release)
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("ServeGracefully returned %v, want nil", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("ServeGracefully did not wait for active runners to finish")
			}
			if running, _ := admission.counts(); running != 0 {
				t.Fatalf("admission reservations left after graceful drain = %d", running)
			}
		})
	}
}

// TestServeGracefullyForceCancelsActiveRunners proves a second shutdown
// request ends the grace early: active runs are canceled, joined, and the
// writer still closes last.
func TestServeGracefullyForceCancelsActiveRunners(t *testing.T) {
	forceCtx, force := context.WithCancel(context.Background())
	defer force()
	started := make(chan struct{}, 1)
	runnerReturned := make(chan struct{}, 1)
	writerClosed := false
	pool := New(Config{
		Concurrency: 1, PollInterval: time.Millisecond,
		ForceShutdown: forceCtx,
		CloseWriter: func() {
			writerClosed = true
			select {
			case <-runnerReturned:
			default:
				t.Error("writer closed before the forced runner returned")
			}
		},
	}, &testClaimer{jobs: []*project.DelegateJob{{ID: "job-active"}}}, &testAdmission{},
		RunnerFunc(func(ctx context.Context, _ *project.DelegateJob, _ time.Duration) error {
			started <- struct{}{}
			<-ctx.Done()
			runnerReturned <- struct{}{}
			return ctx.Err()
		}), Observer{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.ServeGracefully(ctx, time.Minute) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		cancel()
		t.Fatal("runner did not start")
	}
	cancel() // first shutdown request: drain
	time.Sleep(10 * time.Millisecond)
	force() // second shutdown request: cancel active runs now
	select {
	case err := <-done:
		if !errors.Is(err, ErrShutdownForced) {
			t.Fatalf("ServeGracefully error = %v, want ErrShutdownForced", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ServeGracefully did not end the grace on the second request")
	}
	if !writerClosed {
		t.Fatal("writer was not closed after a forced shutdown")
	}
}

func TestServeGracefullyCancelsActiveRunnerAfterGrace(t *testing.T) {
	claimer := &testClaimer{jobs: []*project.DelegateJob{{ID: "job-active"}, {ID: "job-queued"}}}
	admission := &testAdmission{}
	started := make(chan struct{}, 1)
	pool := New(Config{Concurrency: 1, PollInterval: time.Millisecond}, claimer, admission, RunnerFunc(func(ctx context.Context, _ *project.DelegateJob, _ time.Duration) error {
		started <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}), Observer{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.ServeGracefully(ctx, 20*time.Millisecond) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		cancel()
		t.Fatal("runner did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, ErrDrainDeadlineExceeded) {
			t.Fatalf("ServeGracefully error = %v, want ErrDrainDeadlineExceeded", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ServeGracefully did not cancel and join its runner")
	}
	if got := claimer.claimCount(); got != 1 {
		t.Fatalf("claims after drain barrier = %d, want 1", got)
	}
	if running, _ := admission.counts(); running != 0 {
		t.Fatalf("admission reservations left after expired drain = %d", running)
	}
}

func TestServeGracefullyTracksClaimCompletedAfterBarrier(t *testing.T) {
	claimStarted := make(chan struct{})
	claimResult := make(chan struct{})
	claimer := &blockingClaim{started: claimStarted, result: claimResult, job: &project.DelegateJob{ID: "claimed-before-barrier"}}
	admission := &testAdmission{}
	runnerStarted := make(chan struct{}, 1)
	runnerRelease := make(chan struct{})
	pool := New(Config{Concurrency: 1}, claimer, admission, RunnerFunc(func(ctx context.Context, _ *project.DelegateJob, _ time.Duration) error {
		runnerStarted <- struct{}{}
		select {
		case <-runnerRelease:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}), Observer{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.ServeGracefully(ctx, time.Second) }()
	select {
	case <-claimStarted:
	case <-time.After(2 * time.Second):
		cancel()
		t.Fatal("claim did not begin")
	}
	cancel()
	close(claimResult)
	select {
	case <-runnerStarted:
	case <-time.After(2 * time.Second):
		close(runnerRelease)
		t.Fatal("successful in-flight claim was not run")
	}
	select {
	case err := <-done:
		close(runnerRelease)
		t.Fatalf("ServeGracefully returned before the in-flight claim's runner finished: %v", err)
	default:
	}
	close(runnerRelease)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ServeGracefully returned %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ServeGracefully did not finish after the in-flight runner")
	}
}

func TestServeGracefullyTreatsCanceledClaimAsNormalShutdown(t *testing.T) {
	claimer := &contextBlockingClaim{started: make(chan struct{})}
	claimErrors := make(chan error, 1)
	pool := New(Config{Concurrency: 1}, claimer, &testAdmission{}, RunnerFunc(func(context.Context, *project.DelegateJob, time.Duration) error {
		t.Fatal("runner called without a claimed job")
		return nil
	}), Observer{ClaimError: func(err error) { claimErrors <- err }})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.ServeGracefully(ctx, time.Second) }()
	select {
	case <-claimer.started:
	case <-time.After(2 * time.Second):
		cancel()
		t.Fatal("claim did not start")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ServeGracefully returned %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ServeGracefully did not stop after the claim context was canceled")
	}
	select {
	case err := <-claimErrors:
		t.Fatalf("shutdown cancellation was reported as a claim failure: %v", err)
	default:
	}
}

func TestServeGracefullyCancelsControlledChildAfterGrace(t *testing.T) {
	claimer := &testClaimer{jobs: []*project.DelegateJob{{ID: "job-with-child"}}}
	started := make(chan struct{}, 1)
	pool := New(Config{Concurrency: 1}, claimer, &testAdmission{}, RunnerFunc(func(ctx context.Context, _ *project.DelegateJob, _ time.Duration) error {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestControlledWorkerChild$")
		cmd.Env = append(os.Environ(), "PANDORX_CONTROLLED_WORKER_CHILD=1")
		if err := cmd.Start(); err != nil {
			return err
		}
		started <- struct{}{}
		return cmd.Wait()
	}), Observer{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.ServeGracefully(ctx, 20*time.Millisecond) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		cancel()
		t.Fatal("controlled child process did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, ErrDrainDeadlineExceeded) {
			t.Fatalf("ServeGracefully error = %v, want ErrDrainDeadlineExceeded", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ServeGracefully did not cancel and wait for the controlled child")
	}
}

func TestControlledWorkerChild(t *testing.T) {
	if os.Getenv("PANDORX_CONTROLLED_WORKER_CHILD") != "1" {
		return
	}
	for {
		time.Sleep(time.Second)
	}
}

func TestServeGracefullyRejectsNonPositiveGrace(t *testing.T) {
	claimer := &testClaimer{jobs: []*project.DelegateJob{{ID: "must-not-be-claimed"}}}
	pool := New(Config{Concurrency: 1}, claimer, &testAdmission{}, RunnerFunc(func(context.Context, *project.DelegateJob, time.Duration) error {
		t.Fatal("runner called for invalid grace period")
		return nil
	}), Observer{})
	if err := pool.ServeGracefully(context.Background(), 0); err == nil {
		t.Fatal("ServeGracefully accepted a zero grace period")
	}
	if claims := claimer.claimCount(); claims != 0 {
		t.Fatalf("claims with invalid grace period = %d, want 0", claims)
	}
}

type blockingClaim struct {
	started chan struct{}
	result  chan struct{}
	job     *project.DelegateJob
}

type contextBlockingClaim struct {
	started chan struct{}
}

func (c *contextBlockingClaim) Claim(ctx context.Context, _ string, _ time.Duration) (*project.DelegateJob, error) {
	close(c.started)
	<-ctx.Done()
	return nil, ctx.Err()
}

func (c *blockingClaim) Claim(context.Context, string, time.Duration) (*project.DelegateJob, error) {
	close(c.started)
	<-c.result
	return c.job, nil
}
