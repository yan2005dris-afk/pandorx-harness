package main

import (
	"context"
	"errors"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// TestHeartbeatReportsLostLease is S7.4: when another worker reclaims the job,
// the heartbeat must report the lost lease so the executor can cancel.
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
	// Put A's lease in the past so B can reclaim it.
	if err := repo.Heartbeat(ctx, leaseOf(claimedA), time.Now().UTC().Add(-time.Hour)); err != nil {
		t.Fatalf("expire lease: %v", err)
	}
	claimedB, err := svc.Claim(ctx, "worker-b", time.Minute)
	if err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if claimedB.LeaseGeneration <= claimedA.LeaseGeneration {
		t.Fatalf("generation did not grow: A=%d B=%d", claimedA.LeaseGeneration, claimedB.LeaseGeneration)
	}

	errs, stop := startHeartbeat(ctx, svc, leaseOf(claimedA), 30*time.Millisecond)
	defer stop()
	select {
	case err, ok := <-errs:
		if !ok || !errors.Is(err, delegate_jobs.ErrLeaseLost) {
			t.Fatalf("heartbeat reported %v (open=%v), want ErrLeaseLost", err, ok)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("heartbeat did not report the lost lease")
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
	errs, stop := startHeartbeat(context.Background(), svc, delegate_jobs.Lease{JobID: "job", WorkerID: "worker", Generation: 1}, 30*time.Millisecond)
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
