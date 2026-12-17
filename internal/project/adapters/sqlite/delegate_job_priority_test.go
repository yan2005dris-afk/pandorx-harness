package sqlite_test

import (
	"context"
	"strings"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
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

func enqueueAgedJob(t *testing.T, repo *projectsqlite.DelegateJobRepositorySQLite, id string, priority int, queuedAt time.Time) {
	t.Helper()
	if err := repo.Enqueue(context.Background(), &project.DelegateJob{
		ID: id, Role: "implementer", Provider: "mock", Model: "m", Task: "task " + id,
		Priority: priority, QueuedAt: queuedAt,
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
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db1.DB)
	enqueuePriorityJob(t, repo, "job-priority", 42)
	// Required capabilities are durable too, not a property of the process.
	if err := repo.Enqueue(context.Background(), &project.DelegateJob{
		ID: "job-caps", Role: "implementer", Provider: "mock", Model: "m", Task: "t",
		RequiredCapabilities: []string{"live_output", "capability_records"},
	}); err != nil {
		t.Fatal(err)
	}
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
	caps, err := projectsqlite.NewDelegateJobRepositorySQLite(db2.DB).Get(context.Background(), "job-caps")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(caps.RequiredCapabilities, ",") != "live_output,capability_records" {
		t.Fatalf("required capabilities after reopen = %v", caps.RequiredCapabilities)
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

// TestPriorityStarvationPromotion is S2: a Job that waited past the aging
// threshold is promoted above newer, higher-priority Jobs, and inside each
// level the order stays deterministic (priority DESC, queue time ASC, seq ASC).
func TestPriorityStarvationPromotion(t *testing.T) {
	first, second := openTwoConnections(t)
	enqueueRepo := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	claimRepo := projectsqlite.NewDelegateJobRepositorySQLite(second.DB)
	ctx := context.Background()
	now := time.Now().UTC()
	enqueueAgedJob(t, enqueueRepo, "old-default", 0, now.Add(-20*time.Minute))
	enqueueAgedJob(t, enqueueRepo, "old-low", -50, now.Add(-16*time.Minute))
	enqueueAgedJob(t, enqueueRepo, "fresh-high", 100, now)
	enqueueAgedJob(t, enqueueRepo, "fresh-default", 0, now)
	enqueueAgedJob(t, enqueueRepo, "recent-low", -10, now.Add(-14*time.Minute))

	policy := project.SchedulingPolicy{PriorityAgingWait: 15 * time.Minute}
	// The urgent level first (oldest wait broken by priority), then the rest
	// by priority: the perpetual high-priority job cannot postpone the low one
	// past the threshold.
	want := []string{"old-default", "old-low", "fresh-high", "fresh-default", "recent-low"}
	for _, wantID := range want {
		claimed, err := claimRepo.ClaimScheduled(ctx, "worker", time.Minute, policy)
		if err != nil {
			t.Fatalf("claim %s: %v", wantID, err)
		}
		if claimed.ID != wantID {
			t.Fatalf("claim order = %q, want %q", claimed.ID, wantID)
		}
	}
}

// TestPriorityStarvationDisabledKeepsPriorityOrder is S2's off switch: without
// a positive wait the claim keeps the WU1 priority/FIFO order.
func TestPriorityStarvationDisabledKeepsPriorityOrder(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	now := time.Now().UTC()
	enqueueAgedJob(t, repo, "old-low", -50, now.Add(-time.Hour))
	enqueueAgedJob(t, repo, "fresh-high", 100, now)

	claimed, err := repo.ClaimScheduled(context.Background(), "worker", time.Minute, project.SchedulingPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	if claimed.ID != "fresh-high" {
		t.Fatalf("claim = %q, want fresh-high with aging disabled", claimed.ID)
	}
}

// TestServiceAppliesAgingWithoutCapacityLimits is S2's wiring: an aging-only
// policy still reaches the scheduled claim, because promotion is a scheduling
// rule even when no capacity limit is configured.
func TestServiceAppliesAgingWithoutCapacityLimits(t *testing.T) {
	first, _ := openTwoConnections(t)
	repo := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	service := delegate_jobs.NewService(repo).WithQueueTTL(0).
		WithSchedulingPolicy(project.SchedulingPolicy{PriorityAgingWait: 15 * time.Minute})
	now := time.Now().UTC()
	enqueueAgedJob(t, repo, "fresh-high", 100, now)
	enqueueAgedJob(t, repo, "old-low", -50, now.Add(-16*time.Minute))

	claimed, err := service.Claim(context.Background(), "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.ID != "old-low" {
		t.Fatalf("claim = %q, want the promoted old-low", claimed.ID)
	}
}
