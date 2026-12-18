package workerpool

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"testing"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// claimThenErrorClaimer hands out one Job and then fails structurally, so an
// executor is active when the errgroup cancels the claim loop.
type claimThenErrorClaimer struct {
	mu     sync.Mutex
	job    *project.DelegateJob
	err    error
	claims int
}

func (c *claimThenErrorClaimer) Claim(context.Context, string, time.Duration) (*project.DelegateJob, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.claims++
	if c.claims == 1 {
		return c.job, nil
	}
	return nil, c.err
}

// TestServeJoinsEveryGoroutineOnStructuralError proves the serve goroutine,
// claimer and executor are joined after a fatal claim error.
func TestServeJoinsEveryGoroutineOnStructuralError(t *testing.T) {
	before := runtime.NumGoroutine()
	claimErr := errors.New("database unavailable")
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	pool := New(Config{Concurrency: 2, PollInterval: time.Hour, CloseWriter: func() {}},
		&claimThenErrorClaimer{job: &project.DelegateJob{ID: "job-structural"}, err: claimErr},
		&testAdmission{},
		RunnerFunc(func(context.Context, *project.DelegateJob, time.Duration) error {
			started <- struct{}{}
			<-release
			return nil
		}), Observer{})
	done := make(chan error, 1)
	go func() { done <- pool.Serve(context.Background()) }()
	<-started
	close(release)
	if err := <-done; !errors.Is(err, claimErr) {
		t.Fatalf("Serve error = %v, want the structural claim error", err)
	}
	requireNoGoroutineLeak(t, before)
}

// TestServeGracefullyJoinsEveryGoroutineOnSecondSignal proves the forced path
// joins the serve goroutine, claimer, executor and writer.
func TestServeGracefullyJoinsEveryGoroutineOnSecondSignal(t *testing.T) {
	before := runtime.NumGoroutine()
	forceCtx, force := context.WithCancel(context.Background())
	defer force()
	started := make(chan struct{}, 1)
	pool := New(Config{Concurrency: 1, PollInterval: time.Millisecond, ForceShutdown: forceCtx, CloseWriter: func() {}},
		&testClaimer{jobs: []*project.DelegateJob{{ID: "job-forced"}}}, &testAdmission{},
		RunnerFunc(func(ctx context.Context, _ *project.DelegateJob, _ time.Duration) error {
			started <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		}), Observer{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.ServeGracefully(ctx, time.Minute) }()
	<-started
	cancel()
	force()
	if err := <-done; !errors.Is(err, ErrShutdownForced) {
		t.Fatalf("ServeGracefully error = %v, want ErrShutdownForced", err)
	}
	requireNoGoroutineLeak(t, before)
}

// TestServeGracefullyJoinsEveryGoroutineOnGraceExpiry proves the deadline path
// joins every owned goroutine after canceling the runners.
func TestServeGracefullyJoinsEveryGoroutineOnGraceExpiry(t *testing.T) {
	before := runtime.NumGoroutine()
	started := make(chan struct{}, 1)
	pool := New(Config{Concurrency: 1, PollInterval: time.Millisecond, CloseWriter: func() {}},
		&testClaimer{jobs: []*project.DelegateJob{{ID: "job-grace"}}}, &testAdmission{},
		RunnerFunc(func(ctx context.Context, _ *project.DelegateJob, _ time.Duration) error {
			started <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		}), Observer{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.ServeGracefully(ctx, 10*time.Millisecond) }()
	<-started
	cancel()
	if err := <-done; !errors.Is(err, ErrDrainDeadlineExceeded) {
		t.Fatalf("ServeGracefully error = %v, want ErrDrainDeadlineExceeded", err)
	}
	requireNoGoroutineLeak(t, before)
}
