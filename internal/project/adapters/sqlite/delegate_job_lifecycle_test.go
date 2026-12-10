package sqlite_test

import (
	"context"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// TestResumedJobGetsFreshQueueTTL is S7.5: a job that waited an hour for a
// human answer must not expire on its original creation time when it is
// claimed again.
func TestResumedJobGetsFreshQueueTTL(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	svc := delegate_jobs.NewService(repo).WithQueueTTL(30 * time.Minute)
	ctx := context.Background()
	enqueueJob(t, repo, "job-resume-ttl")

	claimed, err := svc.Claim(ctx, "worker-1", time.Minute)
	if err != nil {
		t.Fatalf("first claim: %v", err)
	}
	if err := svc.PauseNeedsInput(ctx, leaseOf(claimed), "Which database?", "lin", "step"); err != nil {
		t.Fatalf("pause: %v", err)
	}
	// The human took an hour to answer: age the original creation time.
	aged := time.Now().UTC().Add(-time.Hour)
	if _, err := first.DB.ExecContext(ctx, `UPDATE delegation_jobs SET created_at = ? WHERE id = ?`, aged, claimed.ID); err != nil {
		t.Fatalf("age job: %v", err)
	}
	if err := svc.ResumeWithAnswer(ctx, claimed.ID, "SQLite"); err != nil {
		t.Fatalf("resume: %v", err)
	}

	resumed, err := svc.Claim(ctx, "worker-2", time.Minute)
	if err != nil {
		t.Fatalf("claim after resume: %v", err)
	}
	if resumed.ID != claimed.ID {
		t.Fatalf("claimed %q, want the resumed job %q", resumed.ID, claimed.ID)
	}
	if !resumed.QueuedAt.After(resumed.CreatedAt) {
		t.Fatalf("queued_at %v was not refreshed after created_at %v", resumed.QueuedAt, resumed.CreatedAt)
	}
}

// TestLastHeartbeatReturnsHeartbeatTime is S3.6: the reported value is the
// heartbeat, not the lease expiry.
func TestLastHeartbeatReturnsHeartbeatTime(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	ctx := context.Background()
	enqueueJob(t, repo, "job-heartbeat")

	claimed, err := repo.Claim(ctx, "worker-1", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	before := time.Now().UTC()
	expiry := before.Add(10 * time.Minute)
	if err := repo.Heartbeat(ctx, leaseOf(claimed), expiry); err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	got, err := repo.LastHeartbeat(ctx, claimed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.IsZero() || got.Before(before.Add(-time.Second)) || got.After(time.Now().UTC().Add(time.Second)) {
		t.Fatalf("LastHeartbeat = %v, want the heartbeat time near %v", got, before)
	}
	if got.Equal(expiry) {
		t.Fatalf("LastHeartbeat returned the lease expiry %v", expiry)
	}
}

// TestLifecycleColumnsMigrate covers S6.1/S3.7: a database created before the
// lifecycle columns existed gets them back (with queued_at backfilled) on open.
func TestLifecycleColumnsMigrate(t *testing.T) {
	path := newTestDBPath(t)
	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	enqueueJob(t, repo, "job-legacy-lifecycle")
	created, err := repo.Get(ctx, "job-legacy-lifecycle")
	if err != nil {
		t.Fatal(err)
	}
	for _, column := range []string{"lease_generation", "queued_at", "started_at", "heartbeat_at"} {
		if _, err := db.DB.ExecContext(ctx, "ALTER TABLE delegation_jobs DROP COLUMN "+column); err != nil {
			t.Fatalf("drop %s: %v", column, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = platsqlite.Open(path)
	if err != nil {
		t.Fatalf("reopen legacy database: %v", err)
	}
	defer db.Close()
	for _, column := range []string{"lease_generation", "queued_at", "started_at", "heartbeat_at"} {
		if !hasColumn(t, db, column) {
			t.Fatalf("column %q was not migrated", column)
		}
	}
	migrated, err := projectsqlite.NewDelegateJobRepositorySQLite(db.DB).Get(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !migrated.QueuedAt.Equal(created.CreatedAt) {
		t.Fatalf("queued_at = %v, want the backfilled created_at %v", migrated.QueuedAt, created.CreatedAt)
	}
}

func hasColumn(t *testing.T, db *platsqlite.DB, column string) bool {
	t.Helper()
	var count int
	if err := db.DB.QueryRow("SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = ?", column).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count > 0
}
