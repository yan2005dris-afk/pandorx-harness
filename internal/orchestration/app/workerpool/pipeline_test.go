package workerpool

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func testJobs(n int) []*project.DelegateJob {
	jobs := make([]*project.DelegateJob, n)
	for i := range jobs {
		jobs[i] = &project.DelegateJob{ID: fmt.Sprintf("job-%02d", i)}
	}
	return jobs
}

// countingAdmission records every reservation: one acquisition per claim and
// one release per admitted Job.
type countingAdmission struct {
	mu                 sync.Mutex
	running, max       int
	acquired, released int
}

func (a *countingAdmission) Acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.running++
	a.acquired++
	if a.running > a.max {
		a.max = a.running
	}
	return nil
}

func (a *countingAdmission) Release() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.running--
	a.released++
}

func (a *countingAdmission) counts() (running, max, acquired, released int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.running, a.max, a.acquired, a.released
}

// TestPipelineBackpressuresClaimsToAdmittedWork proves the claimer reserves a
// slot before claiming: while every executor is busy it neither claims nor
// acquires admission beyond concurrency, and executions never exceed it.
func TestPipelineBackpressuresClaimsToAdmittedWork(t *testing.T) {
	const concurrency = 3
	claimer := &testClaimer{jobs: testJobs(8)}
	admission := &countingAdmission{}
	started := make(chan struct{}, 8)
	release := make(chan struct{})
	var mu sync.Mutex
	active, maxActive, ran := 0, 0, 0
	runner := RunnerFunc(func(ctx context.Context, _ *project.DelegateJob, _ time.Duration) error {
		mu.Lock()
		active++
		ran++
		if active > maxActive {
			maxActive = active
		}
		mu.Unlock()
		started <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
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
			t.Fatalf("only %d executors started", i)
		}
	}
	// All slots are held by admitted Jobs: the claimer is blocked before the
	// next claim and the next admission acquisition.
	if claims := claimer.claimCount(); claims != concurrency {
		t.Fatalf("claims while saturated = %d, want %d", claims, concurrency)
	}
	if _, _, acquired, _ := admission.counts(); acquired != concurrency {
		t.Fatalf("admission acquisitions while saturated = %d, want %d", acquired, concurrency)
	}
	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Drain: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Drain did not finish")
	}
	mu.Lock()
	gotMax, gotRan := maxActive, ran
	mu.Unlock()
	if gotMax != concurrency || gotRan != 8 {
		t.Fatalf("max simultaneous executions = %d and executions = %d, want %d and 8", gotMax, gotRan, concurrency)
	}
	if running, _, acquired, released := admission.counts(); running != 0 || acquired != released {
		t.Fatalf("admission running=%d acquired=%d released=%d, want 0 and equal", running, acquired, released)
	}
}

type tokenCheckingClaimer struct {
	inner     Claimer
	admission *countingAdmission
	t         *testing.T
	mu        sync.Mutex
	claims    int
}

func (c *tokenCheckingClaimer) Claim(ctx context.Context, workerID string, ttl time.Duration) (*project.DelegateJob, error) {
	if running, _, _, _ := c.admission.counts(); running < 1 {
		c.t.Errorf("claim ran without an admission token held")
	}
	c.mu.Lock()
	c.claims++
	c.mu.Unlock()
	return c.inner.Claim(ctx, workerID, ttl)
}

func (c *tokenCheckingClaimer) claimCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.claims
}

// TestPipelineTransfersAdmissionToken proves the token is acquired once before
// each claim and released once by the executor, never acquired again there.
func TestPipelineTransfersAdmissionToken(t *testing.T) {
	const concurrency = 2
	admission := &countingAdmission{}
	claimer := &tokenCheckingClaimer{inner: &testClaimer{jobs: testJobs(6)}, admission: admission, t: t}
	var executions atomic.Int64
	pool := New(
		Config{Concurrency: concurrency, LeaseTTL: time.Minute, OnceRetry: time.Millisecond, OnceStartupGrace: time.Millisecond},
		claimer, admission,
		RunnerFunc(func(context.Context, *project.DelegateJob, time.Duration) error {
			executions.Add(1)
			return nil
		}),
		Observer{},
	)
	if err := pool.Drain(context.Background()); err != nil {
		t.Fatalf("Drain: %v", err)
	}
	running, max, acquired, released := admission.counts()
	if running != 0 || acquired != released || acquired != claimer.claimCount() {
		t.Fatalf("admission running=%d acquired=%d released=%d claims=%d, want 0 and one token per claim", running, acquired, released, claimer.claimCount())
	}
	if max > concurrency {
		t.Fatalf("maximum admission tokens = %d, want <= %d", max, concurrency)
	}
	if got := executions.Load(); got != 6 {
		t.Fatalf("executions = %d, want 6", got)
	}
}

// overlapClaimer records how many claim calls are in flight at once.
type overlapClaimer struct {
	inner       Claimer
	mu          sync.Mutex
	flight, max int
}

func (c *overlapClaimer) Claim(ctx context.Context, workerID string, ttl time.Duration) (*project.DelegateJob, error) {
	c.mu.Lock()
	c.flight++
	c.max = max(c.max, c.flight)
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.flight--
		c.mu.Unlock()
	}()
	return c.inner.Claim(ctx, workerID, ttl)
}

func (c *overlapClaimer) maxClaims() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.max
}

// TestPipelineSerializesClaimHousekeeping proves one claimer: a claim (and the
// housekeeping it performs) never overlaps another claim.
func TestPipelineSerializesClaimHousekeeping(t *testing.T) {
	claimer := &overlapClaimer{inner: &testClaimer{jobs: testJobs(9)}}
	pool := New(
		Config{Concurrency: 3, LeaseTTL: time.Minute, OnceRetry: time.Millisecond, OnceStartupGrace: time.Millisecond},
		claimer, &countingAdmission{},
		RunnerFunc(func(context.Context, *project.DelegateJob, time.Duration) error { return nil }),
		Observer{},
	)
	if err := pool.Drain(context.Background()); err != nil {
		t.Fatalf("Drain: %v", err)
	}
	if max := claimer.maxClaims(); max != 1 {
		t.Fatalf("maximum simultaneous claims = %d, want 1", max)
	}
}

type saturatedClaimer struct {
	mu     sync.Mutex
	claims int
}

func (c *saturatedClaimer) Claim(context.Context, string, time.Duration) (*project.DelegateJob, error) {
	c.mu.Lock()
	c.claims++
	c.mu.Unlock()
	return nil, delegate_jobs.ErrCapacitySaturated
}

func (c *saturatedClaimer) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.claims
}

// TestPipelineCapacitySaturationWaitsWithoutBusyLoop proves capacity
// saturation is retried with a cancelable wait, not a spin.
func TestPipelineCapacitySaturationWaitsWithoutBusyLoop(t *testing.T) {
	claimer := &saturatedClaimer{}
	pool := New(Config{Concurrency: 1, PollInterval: 10 * time.Millisecond}, claimer, &countingAdmission{}, RunnerFunc(func(context.Context, *project.DelegateJob, time.Duration) error {
		t.Error("runner called without a claimed job")
		return nil
	}), Observer{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- pool.Serve(ctx) }()
	time.Sleep(60 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Serve error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not stop after cancellation")
	}
	if claims := claimer.count(); claims < 2 || claims > 12 {
		t.Fatalf("claims in 60ms at a 10ms wait = %d, want 2..12 (retried, not spun)", claims)
	}
}
