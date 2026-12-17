package sqlite_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func enqueueScopedJob(t *testing.T, repo *projectsqlite.DelegateJobRepositorySQLite, id, provider, model string) {
	t.Helper()
	if err := repo.Enqueue(context.Background(), &project.DelegateJob{
		ID: id, Role: "implementer", Provider: provider, Model: model, Task: "task " + id,
	}); err != nil {
		t.Fatalf("enqueue %s: %v", id, err)
	}
}

// claimWant asserts one scheduled claim: a job or a typed error.
func claimWant(t *testing.T, repo *projectsqlite.DelegateJobRepositorySQLite, ctx context.Context, policy project.SchedulingPolicy, wantID string, wantErr error) *project.DelegateJob {
	t.Helper()
	job, err := repo.ClaimScheduled(ctx, "worker", time.Minute, policy)
	if wantErr != nil {
		if !errors.Is(err, wantErr) || job != nil {
			t.Fatalf("claim = %+v, %v; want %v", job, err, wantErr)
		}
		return nil
	}
	if err != nil || job.ID != wantID {
		t.Fatalf("claim = %+v, %v; want %s", job, err, wantID)
	}
	return job
}

// TestClaimRespectsCapacityAcrossConnections is S1: global, provider and
// provider/model limits are shared by every connection, a saturated scope does
// not hide another, and finishing a job frees its scopes.
func TestClaimRespectsCapacityAcrossConnections(t *testing.T) {
	first, second := openTwoConnections(t)
	repoA := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	repoB := projectsqlite.NewDelegateJobRepositorySQLite(second.DB)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Enqueue order is claim order at equal priority.
	enqueueScopedJob(t, repoA, "opus-1", "claude", "opus")
	enqueueScopedJob(t, repoA, "opus-2", "claude", "opus")
	enqueueScopedJob(t, repoA, "sonnet-1", "claude", "sonnet")
	enqueueScopedJob(t, repoA, "gemini-1", "gemini", "pro")
	policy := project.SchedulingPolicy{
		GlobalLimit:    4,
		ProviderLimits: map[string]int{"claude": 2, "gemini": 1},
		ModelLimits:    map[string]int{"claude/opus": 1},
	}

	a := claimWant(t, repoA, ctx, policy, "opus-1", nil)
	// opus is saturated: claude still has a provider slot, so sonnet runs.
	claimWant(t, repoB, ctx, policy, "sonnet-1", nil)
	claimWant(t, repoA, ctx, policy, "gemini-1", nil)
	// Only the model-saturated opus-2 is left: backpressure, not empty queue.
	claimWant(t, repoB, ctx, policy, "", delegate_jobs.ErrCapacitySaturated)
	// Finishing the opus job frees its provider and model slots.
	if err := repoA.Complete(ctx, leaseOf(a), "lin-1", "step-1", "out", time.Now().UTC()); err != nil {
		t.Fatalf("complete %s: %v", a.ID, err)
	}
	claimWant(t, repoB, ctx, policy, "opus-2", nil)
}

// TestClaimDistinguishesEmptyQueueFromCapacity is S1's error contract: an
// empty queue is not backpressure.
func TestClaimDistinguishesEmptyQueueFromCapacity(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	ctx := context.Background()
	enqueueScopedJob(t, repo, "only", "mock", "m")
	enqueueScopedJob(t, repo, "waits", "mock", "m")
	policy := project.SchedulingPolicy{GlobalLimit: 1}
	claimWant(t, repo, ctx, policy, "only", nil)
	claimWant(t, repo, ctx, policy, "", delegate_jobs.ErrCapacitySaturated)
	claimWant(t, repo, ctx, project.SchedulingPolicy{}, "waits", nil)
	if _, err := repo.ClaimScheduled(ctx, "worker", time.Minute, project.SchedulingPolicy{}); !errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
		t.Fatalf("empty queue = %v, want ErrNoQueuedJob", err)
	}
}

// TestConcurrentScheduledClaimsNeverExceedCapacity is S1 under real
// contention: independent goroutines on two connections can never take more
// slots than the shared limit.
func TestConcurrentScheduledClaimsNeverExceedCapacity(t *testing.T) {
	first, second := openTwoConnections(t)
	repos := []*projectsqlite.DelegateJobRepositorySQLite{
		projectsqlite.NewDelegateJobRepositorySQLite(first.DB),
		projectsqlite.NewDelegateJobRepositorySQLite(second.DB),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	const jobs = 8
	for i := 0; i < jobs; i++ {
		enqueueScopedJob(t, repos[0], fmt.Sprintf("race-%d", i), "mock", "m")
	}
	policy := project.SchedulingPolicy{GlobalLimit: 2}

	var wg sync.WaitGroup
	claimed := make(chan *project.DelegateJob, jobs)
	failures := make(chan error, jobs)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			job, err := repos[i%len(repos)].ClaimScheduled(ctx, fmt.Sprintf("worker-%d", i), time.Minute, policy)
			if err != nil {
				failures <- err
				return
			}
			claimed <- job
		}(i)
	}
	wg.Wait()
	close(claimed)
	close(failures)

	ids := map[string]bool{}
	for job := range claimed {
		if ids[job.ID] {
			t.Fatalf("job %s claimed twice", job.ID)
		}
		ids[job.ID] = true
	}
	if len(ids) != 2 {
		t.Fatalf("concurrent claims = %d, want exactly the global limit 2", len(ids))
	}
	for err := range failures {
		if !errors.Is(err, delegate_jobs.ErrCapacitySaturated) {
			t.Fatalf("concurrent claim error = %v, want ErrCapacitySaturated", err)
		}
	}
}
