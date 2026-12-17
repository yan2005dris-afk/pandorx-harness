package sqlite_test

import (
	"context"
	"strings"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func enqueuePriorityJob(t *testing.T, repo *projectsqlite.DelegateJobRepositorySQLite, id string, priority int) {
	t.Helper()
	if err := repo.Enqueue(context.Background(), &project.DelegateJob{
		ID: id, Role: "implementer", Provider: "mock", Model: "m", Task: "task " + id, Priority: priority,
	}); err != nil {
		t.Fatalf("enqueue %s: %v", id, err)
	}
}

// TestClaimPriorityOrder is S2: the claim takes the highest priority first,
// breaks ties by seq (FIFO), and keeps the historical FIFO order at priority 0.
func TestClaimPriorityOrder(t *testing.T) {
	db, err := platsqlite.Open(newTestDBPath(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	for _, job := range []struct {
		id       string
		priority int
	}{
		{"job-low", -5},
		{"job-default", 0},
		{"job-high", 10},
		{"job-high-tie", 10},
		{"job-default-2", 0},
		{"job-lowest", -100},
	} {
		enqueuePriorityJob(t, repo, job.id, job.priority)
	}
	want := []string{"job-high", "job-high-tie", "job-default", "job-default-2", "job-low", "job-lowest"}
	for _, wantID := range want {
		claimed, err := repo.Claim(ctx, "worker", time.Minute)
		if err != nil {
			t.Fatalf("claim %s: %v", wantID, err)
		}
		if claimed.ID != wantID {
			t.Fatalf("claim order = %q, want %q", claimed.ID, wantID)
		}
	}
}

// TestEnqueuePersistsPriorityAcrossReopen is S8: priority is durable, not a
// property of the process that enqueued the job.
func TestEnqueuePersistsPriorityAcrossReopen(t *testing.T) {
	path := newTestDBPath(t)
	db1, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	enqueuePriorityJob(t, projectsqlite.NewDelegateJobRepositorySQLite(db1.DB), "job-priority", 42)
	if err := db1.Close(); err != nil {
		t.Fatal(err)
	}

	db2, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	got, err := projectsqlite.NewDelegateJobRepositorySQLite(db2.DB).Get(context.Background(), "job-priority")
	if err != nil {
		t.Fatal(err)
	}
	if got.Priority != 42 {
		t.Fatalf("priority after reopen = %d, want 42", got.Priority)
	}
}

func TestEnqueueRejectsPriorityOutsideRange(t *testing.T) {
	repo, _ := newTestDelegateRepo(t)
	for _, priority := range []int{-101, 101} {
		err := repo.Enqueue(context.Background(), &project.DelegateJob{
			ID: "job-invalid", Role: "implementer", Provider: "mock", Model: "m", Task: "t", Priority: priority,
		})
		if err == nil || !strings.Contains(err.Error(), "priority") {
			t.Fatalf("priority %d: err = %v, want a priority range error", priority, err)
		}
	}
}
