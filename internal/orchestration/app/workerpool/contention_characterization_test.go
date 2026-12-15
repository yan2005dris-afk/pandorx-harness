package workerpool

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

const contentionJobCount = 32

type observedSQLiteClaimer struct {
	inner                Claimer
	mu                   sync.Mutex
	ids                  map[string]int
	successfulClaimTimes []time.Duration
	emptyClaims          int
	err                  []error
}

func (c *observedSQLiteClaimer) Claim(ctx context.Context, workerID string, leaseTTL time.Duration) (*project.DelegateJob, error) {
	started := time.Now()
	job, err := c.inner.Claim(ctx, workerID, leaseTTL)
	c.mu.Lock()
	defer c.mu.Unlock()
	if job != nil {
		c.ids[job.ID]++
		c.successfulClaimTimes = append(c.successfulClaimTimes, time.Since(started))
	} else if errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
		c.emptyClaims++
	}
	if err != nil && !errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
		c.err = append(c.err, err)
	}
	return job, err
}

func (c *observedSQLiteClaimer) snapshot() (map[string]int, []time.Duration, int, []error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ids := make(map[string]int, len(c.ids))
	for id, count := range c.ids {
		ids[id] = count
	}
	return ids, append([]time.Duration(nil), c.successfulClaimTimes...), c.emptyClaims, append([]error(nil), c.err...)
}

type sqliteContentionRunner struct {
	repo    *projectsqlite.DelegateJobRepositorySQLite
	ready   chan<- struct{}
	release <-chan struct{}
	mu      sync.Mutex
	active  int
	max     int
	errors  []error
}

func (r *sqliteContentionRunner) Run(ctx context.Context, job *project.DelegateJob, _ time.Duration) error {
	r.mu.Lock()
	r.active++
	if r.active > r.max {
		r.max = r.active
	}
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.active--
		r.mu.Unlock()
	}()

	select {
	case r.ready <- struct{}{}:
	default:
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-r.release:
	}

	lease := delegate_jobs.Lease{JobID: job.ID, WorkerID: job.ClaimedBy, Generation: job.LeaseGeneration, AttemptID: job.AttemptID}
	if err := r.repo.Heartbeat(ctx, lease, time.Now().UTC().Add(time.Minute)); err != nil {
		r.recordError(err)
		return err
	}
	err := r.repo.Complete(ctx, lease, "synthetic-lineage", "synthetic-step", "synthetic-output", time.Now().UTC())
	if err != nil {
		r.recordError(err)
	}
	return err
}

func (r *sqliteContentionRunner) recordError(err error) {
	r.mu.Lock()
	r.errors = append(r.errors, err)
	r.mu.Unlock()
}

func (r *sqliteContentionRunner) snapshot() (int, []error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.max, append([]error(nil), r.errors...)
}

func TestSQLiteWorkerContentionByConcurrency(t *testing.T) {
	for _, concurrency := range []int{1, 2, 4, 8} {
		t.Run(fmt.Sprintf("concurrency_%d", concurrency), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			t.Cleanup(cancel)
			db, err := platsqlite.Open(filepath.Join(t.TempDir(), "worker.db"), platsqlite.ScopeWorkspace)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
			for i := range contentionJobCount {
				job := &project.DelegateJob{ID: fmt.Sprintf("contention-%02d", i), Role: "implementer", Task: fmt.Sprintf("synthetic task %02d", i), State: string(project.DelegateJobQueued)}
				if err := repo.Enqueue(ctx, job); err != nil {
					t.Fatalf("enqueue %s: %v", job.ID, err)
				}
			}

			claimer := &observedSQLiteClaimer{inner: repo, ids: make(map[string]int)}
			ready := make(chan struct{}, concurrency)
			release := make(chan struct{})
			var releaseOnce sync.Once
			releaseRunners := func() { releaseOnce.Do(func() { close(release) }) }
			runner := &sqliteContentionRunner{repo: repo, ready: ready, release: release}
			admission := &testAdmission{}
			pool := New(Config{Concurrency: concurrency, LeaseTTL: time.Minute}, claimer, admission, runner, Observer{})
			done := make(chan error, 1)
			poolDone := false
			startedAt := time.Now()
			go func() { done <- pool.Drain(ctx) }()
			t.Cleanup(func() {
				releaseRunners()
				cancel()
				if poolDone {
					return
				}
				select {
				case <-done:
				case <-time.After(time.Second):
					t.Error("worker pool did not stop")
				}
			})

			for i := 0; i < concurrency; i++ {
				select {
				case <-ready:
				case <-ctx.Done():
					t.Fatalf("workers did not reach synchronized write phase: %v", ctx.Err())
				}
			}
			releaseRunners()
			select {
			case err := <-done:
				poolDone = true
				if err != nil {
					t.Fatalf("drain: %v", err)
				}
			case <-ctx.Done():
				t.Fatalf("drain timed out: %v", ctx.Err())
			}
			elapsed := time.Since(startedAt)

			ids, claimTimes, emptyClaims, claimErrors := claimer.snapshot()
			maxActive, runnerErrors := runner.snapshot()
			running, admissionMax := admission.counts()
			if running != 0 {
				t.Errorf("admission slots still held: %d", running)
			}
			jobs, err := repo.List(ctx)
			if err != nil {
				t.Fatalf("list jobs: %v", err)
			}
			if len(jobs) != contentionJobCount || len(ids) != contentionJobCount {
				t.Fatalf("jobs=%d unique_claims=%d, want %d each", len(jobs), len(ids), contentionJobCount)
			}
			for _, job := range jobs {
				if job.State != string(project.DelegateJobDone) || ids[job.ID] != 1 {
					t.Errorf("job %s: state=%s claims=%d, want done/1", job.ID, job.State, ids[job.ID])
				}
			}
			busyErrors := 0
			for _, err := range append(claimErrors, runnerErrors...) {
				if strings.Contains(strings.ToLower(err.Error()), "busy") || strings.Contains(strings.ToLower(err.Error()), "locked") {
					busyErrors++
				}
			}
			sort.Slice(claimTimes, func(i, j int) bool { return claimTimes[i] < claimTimes[j] })
			t.Logf("workers=%d jobs=%d max_runner_active=%d admission_max=%d successful_claims=%d empty_claims=%d claim_p50=%s claim_p95=%s busy_locked_returned=%d runner_errors=%d elapsed=%s",
				concurrency, len(jobs), maxActive, admissionMax, len(claimTimes), emptyClaims, durationPercentile(claimTimes, .50), durationPercentile(claimTimes, .95), busyErrors, len(runnerErrors), elapsed)
			if maxActive > concurrency || admissionMax > concurrency {
				t.Fatalf("worker concurrency exceeded: runner=%d admission=%d configured=%d", maxActive, admissionMax, concurrency)
			}
		})
	}
}

func durationPercentile(values []time.Duration, p float64) time.Duration {
	if len(values) == 0 {
		return 0
	}
	index := int(float64(len(values))*p+0.999999) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(values) {
		index = len(values) - 1
	}
	return values[index]
}
