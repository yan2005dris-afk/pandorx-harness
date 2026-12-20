package sqlite_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// TestExpiredLeaseIsReconciledOnceAfterRestart is A32.2: a worker dies holding
// a lease, the database is reopened as a restart would, and the next claim
// reconciles it exactly once. No second owner, no extra attempt and no
// automatic retry of an indeterminate remote effect.
func TestExpiredLeaseIsReconciledOnceAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "restart.db")
	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	enqueueJob(t, repo, "job-restart")
	claimed, err := repo.Claim(ctx, "worker-A", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	// The worker died: its lease is in the past and nobody renewed it.
	if err := repo.Heartbeat(ctx, leaseOf(claimed), time.Now().UTC().Add(-time.Minute)); err != nil {
		t.Fatalf("expire the lease: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close before restart: %v", err)
	}

	reopened, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	repoB := projectsqlite.NewDelegateJobRepositorySQLite(reopened.DB)

	// The dead worker's lease is never taken over: the claim only reconciles it.
	if _, err := repoB.Claim(ctx, "worker-B", time.Minute); !errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
		t.Fatalf("claim after restart = %v, want ErrNoQueuedJob", err)
	}
	stored, err := repoB.Get(ctx, claimed.ID)
	if err != nil {
		t.Fatalf("get after restart: %v", err)
	}
	if stored.State != string(project.DelegateJobFailed) || stored.ResultCode != "lease_expired_indeterminate" ||
		stored.LeaseGeneration != claimed.LeaseGeneration || stored.ClaimedBy != "" {
		t.Fatalf("job after restart = %+v, want the indeterminate failure of the same generation", stored)
	}
	attempts, err := repoB.ListAttempts(ctx, claimed.ID)
	if err != nil {
		t.Fatalf("list attempts: %v", err)
	}
	if len(attempts) != 1 || attempts[0].ID != claimed.AttemptID || attempts[0].State != project.DelegateAttemptLeaseLost {
		t.Fatalf("attempts after restart = %+v, want the original attempt marked lease_lost", attempts)
	}

	indeterminateEvents := func() int {
		t.Helper()
		events, err := repoB.ListJobEvents(ctx, claimed.ID, 0, 50)
		if err != nil {
			t.Fatalf("list events: %v", err)
		}
		count := 0
		for _, event := range events {
			if event.CauseCode == project.JobEventCauseLeaseExpiredIndeterminate {
				count++
			}
		}
		return count
	}
	if got := indeterminateEvents(); got != 1 {
		t.Fatalf("indeterminate events = %d, want exactly 1", got)
	}
	// A second claim pass finds nothing and duplicates no evidence.
	if _, err := repoB.Claim(ctx, "worker-C", time.Minute); !errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
		t.Fatalf("second claim after restart = %v, want ErrNoQueuedJob", err)
	}
	if got := indeterminateEvents(); got != 1 {
		t.Fatalf("indeterminate events after a second claim = %d, want still 1", got)
	}
}
