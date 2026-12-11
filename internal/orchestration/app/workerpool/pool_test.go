package workerpool

import (
	"context"
	"errors"
	"fmt"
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
