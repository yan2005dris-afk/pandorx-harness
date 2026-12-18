package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/workerpool"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// TestHeartbeatReportsLostLease confirms that an expired lease is terminalized
// as indeterminate and the old worker is told to stop.
func TestHeartbeatReportsLostLease(t *testing.T) {
	db, err := platsqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	svc := delegate_jobs.NewService(repo)
	ctx := context.Background()

	if err := svc.Enqueue(ctx, &project.DelegateJob{
		ID: "hb-job", Role: "implementer", Provider: "mock", Model: "m", Task: "x",
	}); err != nil {
		t.Fatal(err)
	}
	claimedA, err := svc.Claim(ctx, "worker-a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	// An expired running lease cannot be safely reclaimed because the provider
	// may have started, so the next claim terminalizes it as indeterminate.
	if err := repo.Heartbeat(ctx, leaseOf(claimedA), time.Now().UTC().Add(-time.Hour)); err != nil {
		t.Fatalf("expire lease: %v", err)
	}
	if _, err := svc.Claim(ctx, "worker-b", time.Minute); !errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
		t.Fatalf("claim after expired lease = %v, want ErrNoQueuedJob", err)
	}

	errs, stop := startHeartbeatForTest(t, ctx, svc, leaseOf(claimedA), 30*time.Millisecond)
	defer stop()
	select {
	case err, ok := <-errs:
		if !ok || !errors.Is(err, delegate_jobs.ErrLeaseLost) {
			t.Fatalf("heartbeat reported %v (open=%v), want ErrLeaseLost", err, ok)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("heartbeat did not report the lost lease")
	}
	got, err := svc.Get(ctx, claimedA.ID)
	if err != nil {
		t.Fatalf("get expired job: %v", err)
	}
	if got.State != string(project.DelegateJobFailed) || got.ResultCode != "lease_expired_indeterminate" || got.LeaseGeneration != claimedA.LeaseGeneration {
		t.Fatalf("expired job = %+v, want terminal indeterminate failure without another generation", got)
	}
	attempts, err := repo.ListAttempts(ctx, claimedA.ID)
	if err != nil {
		t.Fatalf("list attempts: %v", err)
	}
	if len(attempts) != 1 || attempts[0].ID != claimedA.AttemptID || attempts[0].State != project.DelegateAttemptLeaseLost {
		t.Fatalf("expired lease attempts = %+v, want only the original lease-lost attempt", attempts)
	}
}

func TestHeartbeatReportsDatabaseFailure(t *testing.T) {
	db, err := platsqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	svc := delegate_jobs.NewService(projectsqlite.NewDelegateJobRepositorySQLite(db.DB))
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	errs, stop := startHeartbeatForTest(t, context.Background(), svc, delegate_jobs.Lease{JobID: "job", WorkerID: "worker", Generation: 1}, 30*time.Millisecond)
	defer stop()
	select {
	case err, ok := <-errs:
		if !ok || err == nil {
			t.Fatalf("heartbeat reported %v (open=%v), want database error", err, ok)
		}
	case <-time.After(time.Second):
		t.Fatal("heartbeat did not report database failure")
	}
}

func TestRenewLeaseRetriesSQLiteContentionUntilSuccess(t *testing.T) {
	contentionErr := errors.New("database is locked")
	service, repo, lease, before := newHeartbeatRetryFixture(t, "heartbeat-retry-success", []error{contentionErr, contentionErr})

	if err := renewLease(context.Background(), newHeartbeatWriter(t, service), lease, time.Hour); err != nil {
		t.Fatalf("renewLease: %v", err)
	}
	if got := repo.attempts(); got != 3 {
		t.Fatalf("heartbeat attempts = %d, want 3 including recovery", got)
	}
	after, err := service.LastHeartbeat(context.Background(), lease.JobID)
	if err != nil {
		t.Fatalf("last heartbeat: %v", err)
	}
	if !after.After(before) {
		t.Fatalf("lease expiry = %s, want renewal after %s", after, before)
	}
}

func TestRenewLeaseExhaustsSQLiteContentionBudget(t *testing.T) {
	contentionErr := errors.New("database is busy")
	service, repo, lease, before := newHeartbeatRetryFixture(t, "heartbeat-retry-exhausted", []error{contentionErr, contentionErr, contentionErr})

	err := renewLease(context.Background(), newHeartbeatWriter(t, service), lease, time.Hour)
	if !errors.Is(err, contentionErr) {
		t.Fatalf("renewLease error = %v, want SQLite contention", err)
	}
	if got := repo.attempts(); got != heartbeatAttempts {
		t.Fatalf("heartbeat attempts = %d, want exhausted budget %d", got, heartbeatAttempts)
	}
	after, err := service.LastHeartbeat(context.Background(), lease.JobID)
	if err != nil {
		t.Fatalf("last heartbeat: %v", err)
	}
	if !after.Equal(before) {
		t.Fatalf("lease expiry changed after failed renewals: before %s, after %s", before, after)
	}
}

func TestRenewLeaseDoesNotRetryPermanentError(t *testing.T) {
	permanentErr := errors.New("disk I/O error")
	service, repo, lease, before := newHeartbeatRetryFixture(t, "heartbeat-permanent-error", []error{permanentErr})

	err := renewLease(context.Background(), newHeartbeatWriter(t, service), lease, time.Hour)
	if !errors.Is(err, permanentErr) {
		t.Fatalf("renewLease error = %v, want permanent error", err)
	}
	if got := repo.attempts(); got != 1 {
		t.Fatalf("heartbeat attempts = %d, want no retry", got)
	}
	after, err := service.LastHeartbeat(context.Background(), lease.JobID)
	if err != nil {
		t.Fatalf("last heartbeat: %v", err)
	}
	if !after.Equal(before) {
		t.Fatalf("lease expiry changed after permanent failure: before %s, after %s", before, after)
	}
}

func newHeartbeatRetryFixture(t *testing.T, jobID string, failures []error) (*delegate_jobs.Service, *workerLeaseHeartbeatRetryRepository, delegate_jobs.Lease, time.Time) {
	t.Helper()
	ctx := context.Background()
	db, err := platsqlite.Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repository := &workerLeaseHeartbeatRetryRepository{
		JobRepository: projectsqlite.NewDelegateJobRepositorySQLite(db.DB),
		failures:      failures,
	}
	service := delegate_jobs.NewService(repository)
	if err := service.Enqueue(ctx, &project.DelegateJob{
		ID: jobID, Role: "implementer", Provider: "mock", Model: "m", Task: "renew heartbeat",
	}); err != nil {
		t.Fatal(err)
	}
	job, err := service.Claim(ctx, "worker-a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	before, err := service.LastHeartbeat(ctx, jobID)
	if err != nil {
		t.Fatal(err)
	}
	return service, repository, leaseOf(job), before
}

type workerLeaseHeartbeatRetryRepository struct {
	delegate_jobs.JobRepository
	failures []error
	calls    int
}

func (r *workerLeaseHeartbeatRetryRepository) Heartbeat(ctx context.Context, lease delegate_jobs.Lease, expiry time.Time) error {
	r.calls++
	if r.calls <= len(r.failures) {
		return r.failures[r.calls-1]
	}
	return r.JobRepository.Heartbeat(ctx, lease, expiry)
}

func (r *workerLeaseHeartbeatRetryRepository) attempts() int {
	return r.calls
}

// newHeartbeatWriter starts a writer around mutator and joins it at cleanup.
func newHeartbeatWriter(t *testing.T, mutator workerpool.JobStateMutator) *workerpool.JobWriter {
	t.Helper()
	writer := workerpool.NewJobWriter(mutator, 1)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := writer.Close(ctx); err != nil {
			t.Errorf("close heartbeat writer: %v", err)
		}
	})
	return writer
}
func startHeartbeatForTest(t *testing.T, ctx context.Context, svc *delegate_jobs.Service, lease delegate_jobs.Lease, ttl time.Duration) (<-chan error, func()) {
	t.Helper()
	errs := make(chan error, 1)
	stop := startHeartbeat(ctx, newHeartbeatWriter(t, svc), lease, ttl, func(err error) {
		errs <- err
	})
	return errs, stop
}
