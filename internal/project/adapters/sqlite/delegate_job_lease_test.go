package sqlite_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// openTwoConnections returns two independent SQLite handles over the same
// workspace database, so a test can simulate two workers in different processes.
func openTwoConnections(t *testing.T) (*platsqlite.DB, *platsqlite.DB) {
	t.Helper()
	path := newTestDBPath(t)
	first, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close() })
	second, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.Close() })
	return first, second
}

func enqueueJob(t *testing.T, repo *projectsqlite.DelegateJobRepositorySQLite, id string) {
	t.Helper()
	if err := repo.Enqueue(context.Background(), &project.DelegateJob{
		ID: id, Role: "implementer", Provider: "mock", Model: "m", Task: "task " + id,
	}); err != nil {
		t.Fatalf("enqueue %s: %v", id, err)
	}
}

// TestTwoWorkersClaimTheSameJobOnce is S7.1: concurrent claims over independent
// connections must produce exactly one winner.
func TestTwoWorkersClaimTheSameJobOnce(t *testing.T) {
	first, second := openTwoConnections(t)
	repoA := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	repoB := projectsqlite.NewDelegateJobRepositorySQLite(second.DB)
	enqueueJob(t, repoA, "job-race")

	type result struct {
		job *project.DelegateJob
		err error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for _, repo := range []*projectsqlite.DelegateJobRepositorySQLite{repoA, repoB} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			job, err := repo.Claim(context.Background(), "worker", time.Minute)
			results <- result{job, err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	winners := 0
	for res := range results {
		switch {
		case res.err == nil && res.job != nil:
			winners++
		case errors.Is(res.err, delegate_jobs.ErrNoQueuedJob):
		default:
			t.Fatalf("unexpected claim result: %+v, %v", res.job, res.err)
		}
	}
	if winners != 1 {
		t.Fatalf("winners = %d, want exactly 1", winners)
	}
}

// TestLostLeaseCannotWrite is S1.5: after another worker reclaims an expired
// lease, the old worker cannot complete, fail or renew the job.
func TestLostLeaseCannotWrite(t *testing.T) {
	first, second := openTwoConnections(t)
	repoA := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	repoB := projectsqlite.NewDelegateJobRepositorySQLite(second.DB)
	ctx := context.Background()
	enqueueJob(t, repoA, "job-fence")

	claimedA, err := repoA.Claim(ctx, "worker-A", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	// Put A's lease in the past (the heartbeat predicate checks the old value).
	if err := repoA.Heartbeat(ctx, leaseOf(claimedA), time.Now().UTC().Add(-time.Hour)); err != nil {
		t.Fatalf("expire lease: %v", err)
	}
	claimedB, err := repoB.Claim(ctx, "worker-B", time.Minute)
	if err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if claimedB.LeaseGeneration <= claimedA.LeaseGeneration {
		t.Fatalf("generation did not grow: A=%d B=%d", claimedA.LeaseGeneration, claimedB.LeaseGeneration)
	}

	old := leaseOf(claimedA)
	now := time.Now().UTC()
	if err := repoA.Complete(ctx, old, "lin-old", "step-old", "stale", now); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("complete with lost lease = %v, want ErrLeaseLost", err)
	}
	if err := repoA.Fail(ctx, old, "stale", now); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("fail with lost lease = %v, want ErrLeaseLost", err)
	}
	if err := repoA.FailProvider(ctx, old, "lin-old", "code", "stale", now); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("fail provider with lost lease = %v, want ErrLeaseLost", err)
	}
	if err := repoA.Heartbeat(ctx, old, now.Add(time.Minute)); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("heartbeat with lost lease = %v, want ErrLeaseLost", err)
	}
	if err := repoA.ExpireClaimed(ctx, old, "stale", now); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("expire with lost lease = %v, want ErrLeaseLost", err)
	}

	current, err := repoB.Get(ctx, claimedB.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.State != string(project.DelegateJobRunning) || current.ClaimedBy != "worker-B" || current.Output != "" {
		t.Fatalf("the old worker mutated the new execution: %+v", current)
	}
}

func TestVerifyLeaseChecksOwnershipWithoutRenewing(t *testing.T) {
	first, second := openTwoConnections(t)
	repoA := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	repoB := projectsqlite.NewDelegateJobRepositorySQLite(second.DB)
	ctx := context.Background()
	enqueueJob(t, repoA, "job-verify-lease")

	claimedA, err := repoA.Claim(ctx, "worker-A", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	leaseA := leaseOf(claimedA)
	service := delegate_jobs.NewService(repoA)
	before, err := repoA.Get(ctx, claimedA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.VerifyLease(ctx, leaseA); err != nil {
		t.Fatalf("verify owned lease: %v", err)
	}
	after, err := repoA.Get(ctx, claimedA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !after.LeaseExpiresAt.Equal(before.LeaseExpiresAt) || !after.HeartbeatAt.Equal(before.HeartbeatAt) {
		t.Fatalf("verification renewed lease: before expiry/heartbeat=%v/%v after=%v/%v", before.LeaseExpiresAt, before.HeartbeatAt, after.LeaseExpiresAt, after.HeartbeatAt)
	}

	wrongWorker := leaseA
	wrongWorker.WorkerID = "worker-other"
	if err := service.VerifyLease(ctx, wrongWorker); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("verify wrong worker = %v, want ErrLeaseLost", err)
	}
	wrongGeneration := leaseA
	wrongGeneration.Generation++
	if err := service.VerifyLease(ctx, wrongGeneration); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("verify wrong generation = %v, want ErrLeaseLost", err)
	}
	if err := repoA.Heartbeat(ctx, leaseA, time.Now().UTC().Add(-time.Hour)); err != nil {
		t.Fatalf("expire lease: %v", err)
	}
	if err := service.VerifyLease(ctx, leaseA); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("verify expired lease = %v, want ErrLeaseLost", err)
	}
	claimedB, err := repoB.Claim(ctx, "worker-B", time.Minute)
	if err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if claimedB.LeaseGeneration <= leaseA.Generation {
		t.Fatalf("generation did not advance: old=%d new=%d", leaseA.Generation, claimedB.LeaseGeneration)
	}
	if err := service.VerifyLease(ctx, leaseA); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("verify reclaimed lease = %v, want ErrLeaseLost", err)
	}
}

// TestTerminalJobIsNotRewritten is S7.3: a lease from a finished execution
// cannot change the terminal state.
func TestTerminalJobIsNotRewritten(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	ctx := context.Background()
	enqueueJob(t, repo, "job-terminal")
	claimed, err := repo.Claim(ctx, "worker-A", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	lease := leaseOf(claimed)
	if err := repo.Complete(ctx, lease, "lin", "step", "done", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := repo.Fail(ctx, lease, "late", time.Now().UTC()); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("fail on terminal job = %v, want ErrLeaseLost", err)
	}
	got, err := repo.Get(ctx, claimed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != string(project.DelegateJobDone) || got.Output != "done" {
		t.Fatalf("terminal state was rewritten: %+v", got)
	}
}
