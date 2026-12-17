package sqlite_test

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"pgregory.net/rapid"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func newTestDelegateRepo(t *testing.T) (delegate_jobs.JobRepository, func()) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "jobs.db")
	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	// DelegateJobRepositorySQLite expects *sql.DB; the wrapper embeds *sql.DB.
	return projectsqlite.NewDelegateJobRepositorySQLite(db.DB), func() { _ = db.Close() }
}

func newTestDBPath(t *testing.T) string {
	return filepath.Join(t.TempDir(), "jobs.db")
}

func TestDelegateJobEnqueueGetPersists(t *testing.T) {
	path := newTestDBPath(t)
	ctx := context.Background()

	db1, err := platsqlite.Open(path)
	if err != nil {
		t.Fatalf("open1: %v", err)
	}
	repo1 := projectsqlite.NewDelegateJobRepositorySQLite(db1.DB)
	job := &project.DelegateJob{
		ID:        "job-1",
		Role:      "orchestrator",
		Phase:     "planning",
		Provider:  "mock",
		Model:     "m1",
		Task:      "add ping",
		TicketID:  "wl_1",
		Skills:    []string{"go-testing"},
		State:     string(project.DelegateJobQueued),
		CreatedAt: time.Now().UTC(),
	}
	if err := repo1.Enqueue(ctx, job); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	_ = db1.Close()

	db2, err := platsqlite.Open(path)
	if err != nil {
		t.Fatalf("open2: %v", err)
	}
	defer db2.Close()
	repo2 := projectsqlite.NewDelegateJobRepositorySQLite(db2.DB)
	got, err := repo2.Get(ctx, "job-1")
	if err != nil {
		t.Fatalf("get after reopen: %v", err)
	}
	if got.Role != "orchestrator" || got.Phase != "planning" || got.Provider != "mock" || got.State != "queued" {
		t.Fatalf("got %+v", got)
	}
	if len(got.Skills) != 1 || got.Skills[0] != "go-testing" {
		t.Fatalf("skills=%v", got.Skills)
	}
}

func TestDelegateJobEnqueueRejectsInvalidInitialState(t *testing.T) {
	repo, _ := newTestDelegateRepo(t)
	ctx := context.Background()
	for _, state := range []string{
		string(project.DelegateJobRunning),
		string(project.DelegateJobNeedsInput),
		string(project.DelegateJobAwaitingReviewApproval),
		string(project.DelegateJobDone),
		string(project.DelegateJobFailed),
		string(project.DelegateJobExpired),
		string(project.DelegateJobSkipped),
		"unexpected",
	} {
		t.Run(state, func(t *testing.T) {
			id := "invalid-initial-state-" + state
			err := repo.Enqueue(ctx, &project.DelegateJob{ID: id, Role: "implementer", Task: "test", State: state})
			if !errors.Is(err, project.ErrInvalidDelegateJobTransition) {
				t.Fatalf("enqueue with state %q = %v, want ErrInvalidDelegateJobTransition", state, err)
			}
			if _, err := repo.Get(ctx, id); !errors.Is(err, delegate_jobs.ErrNotFound) {
				t.Fatalf("get rejected job = %v, want ErrNotFound", err)
			}
		})
	}
}

func TestDelegateJobClaimCompleteFail(t *testing.T) {
	repo, _ := newTestDelegateRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()

	tests := []struct {
		name string
		// setup enqueues these jobs
		enqueue []string
	}{
		{"claim", []string{"job-a"}},
	}
	_ = tests

	for _, id := range []string{"job-a", "job-b"} {
		if err := repo.Enqueue(ctx, &project.DelegateJob{
			ID: id, Role: "implementer", Provider: "mock", Model: "m", Task: "t-" + id, CreatedAt: now,
		}); err != nil {
			t.Fatalf("enqueue %s: %v", id, err)
		}
	}

	claimed, err := repo.Claim(ctx, "worker-1", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if claimed.State != "running" || claimed.ClaimedBy != "worker-1" || claimed.LeaseExpiresAt.IsZero() {
		t.Fatalf("claimed %+v", claimed)
	}
	// Get reflects running
	got, err := repo.Get(ctx, claimed.ID)
	if err != nil {
		t.Fatalf("get claimed: %v", err)
	}
	if got.State != "running" {
		t.Fatalf("state=%q", got.State)
	}
	if err := repo.Complete(ctx, leaseOf(claimed), "lin-1", "step-1", "out", now.Add(time.Minute)); err != nil {
		t.Fatalf("complete: %v", err)
	}
	done, _ := repo.Get(ctx, claimed.ID)
	if done.State != "done" || done.LineageID != "lin-1" || done.Output != "out" {
		t.Fatalf("done %+v", done)
	}

	// Next claim gets the other queued job
	claimed2, err := repo.Claim(ctx, "worker-1", time.Minute)
	if err != nil {
		t.Fatalf("claim2: %v", err)
	}
	if err := repo.Fail(ctx, leaseOf(claimed2), "boom", now.Add(time.Minute)); err != nil {
		t.Fatalf("fail: %v", err)
	}
	failed, _ := repo.Get(ctx, claimed2.ID)
	if failed.State != "failed" || failed.Error != "boom" {
		t.Fatalf("failed %+v", failed)
	}

	// No more claimable
	_, err = repo.Claim(ctx, "worker-1", time.Minute)
	if !errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
		t.Fatalf("expected ErrNoQueuedJob, got %v", err)
	}
}

func TestDelegateJobDoesNotReclaimExpiredLease(t *testing.T) {
	repo, _ := newTestDelegateRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()

	if err := repo.Enqueue(ctx, &project.DelegateJob{
		ID: "job-exp", Role: "implementer", Provider: "mock", Model: "m", Task: "x", CreatedAt: now,
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := repo.Claim(ctx, "worker-dead", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	// Force lease expiry into the past.
	expired := now.Add(-time.Hour)
	if err := repo.Heartbeat(ctx, leaseOf(claimed), expired); err != nil {
		t.Fatalf("heartbeat expire: %v", err)
	}
	// An expired running lease is indeterminate: do not hand the same
	// execution to another worker, because the provider may have started.
	if _, err := repo.Claim(ctx, "worker-2", time.Minute); !errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
		t.Fatalf("claim after expired lease = %v, want ErrNoQueuedJob", err)
	}
	failed, err := repo.Get(ctx, claimed.ID)
	if err != nil {
		t.Fatalf("get expired job: %v", err)
	}
	if failed.State != string(project.DelegateJobFailed) || failed.ResultCode != "lease_expired_indeterminate" {
		t.Fatalf("expired job = %+v, want terminal indeterminate failure", failed)
	}
	attemptReader, ok := repo.(delegate_jobs.AttemptQueryRepository)
	if !ok {
		t.Fatal("repository does not implement AttemptQueryRepository")
	}
	attempts, err := attemptReader.ListAttempts(ctx, claimed.ID)
	if err != nil {
		t.Fatalf("list attempts: %v", err)
	}
	if len(attempts) != 1 || attempts[0].State != project.DelegateAttemptLeaseLost || attempts[0].ResultCode != "lease_expired_indeterminate" {
		t.Fatalf("expired lease attempts = %+v, want one indeterminate attempt", attempts)
	}
}

// leaseOf builds the lease a worker holds after claiming job.
func leaseOf(job *project.DelegateJob) delegate_jobs.Lease {
	return delegate_jobs.Lease{JobID: job.ID, WorkerID: job.ClaimedBy, Generation: job.LeaseGeneration, AttemptID: job.AttemptID}
}

func TestDelegateJobCountQueuedAndList(t *testing.T) {
	repo, _ := newTestDelegateRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, id := range []string{"j1", "j2", "j3"} {
		_ = repo.Enqueue(ctx, &project.DelegateJob{ID: id, Role: "r", Provider: "mock", Model: "m", Task: "t", CreatedAt: now})
	}
	n, err := repo.CountQueued(ctx)
	if err != nil || n != 3 {
		t.Fatalf("count=%d err=%v", n, err)
	}
	_, _ = repo.Claim(ctx, "w", time.Minute)
	n, _ = repo.CountQueued(ctx)
	if n != 2 {
		t.Fatalf("count after claim=%d", n)
	}
	queued, err := repo.List(ctx, "queued")
	if err != nil || len(queued) != 2 {
		t.Fatalf("list queued=%d err=%v", len(queued), err)
	}
}

// TestDelegateJobClaimGivesEveryWorkerAJobUnderContention reproduces the
// race the worker hits when there are more workers than the retry budget:
// the worker that loses the race must move to another job instead of
// fighting over the same one until it gives up and leaves the job queued.
func TestDelegateJobClaimGivesEveryWorkerAJobUnderContention(t *testing.T) {
	const workers = 8
	repo, _ := newTestDelegateRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for i := 0; i < workers; i++ {
		if err := repo.Enqueue(ctx, &project.DelegateJob{
			ID:        "cont-" + strconv.Itoa(i),
			Role:      "r",
			Provider:  "mock",
			Model:     "m",
			Task:      "t",
			CreatedAt: now,
		}); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
	}

	// Every worker starts claiming at the same instant, so the race is real.
	start := make(chan struct{})
	results := make(chan string, workers)
	for i := 0; i < workers; i++ {
		go func(i int) {
			<-start
			job, err := repo.Claim(ctx, "worker-"+strconv.Itoa(i), time.Minute)
			if err != nil {
				results <- ""
				return
			}
			results <- job.ID
		}(i)
	}
	close(start)

	seen := map[string]bool{}
	for i := 0; i < workers; i++ {
		id := <-results
		if id == "" {
			t.Fatalf("a worker claimed no job with %d jobs and %d workers", workers, workers)
		}
		if seen[id] {
			t.Fatalf("job %q claimed twice", id)
		}
		seen[id] = true
	}
	if len(seen) != workers {
		t.Fatalf("claimed %d distinct jobs, want %d", len(seen), workers)
	}
}

func TestDelegateJobClaimIsExclusiveUnderConcurrency(t *testing.T) {
	tests := []struct {
		name   string
		jobs   int
		claims int
	}{
		{name: "two workers one job", jobs: 1, claims: 2},
		{name: "four workers four jobs", jobs: 4, claims: 4},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo, _ := newTestDelegateRepo(t)
			ctx := context.Background()
			now := time.Now().UTC()
			for i := 0; i < tc.jobs; i++ {
				id := "conc-" + string(rune('a'+i))
				_ = repo.Enqueue(ctx, &project.DelegateJob{ID: id, Role: "r", Provider: "mock", Model: "m", Task: "t", CreatedAt: now})
			}
			type result struct {
				id  string
				err error
			}
			results := make(chan result, tc.claims)
			for i := 0; i < tc.claims; i++ {
				i := i
				go func() {
					job, err := repo.Claim(ctx, "worker-"+string(rune('0'+i)), time.Minute)
					id := ""
					if job != nil {
						id = job.ID
					}
					results <- result{id: id, err: err}
				}()
			}
			seen := map[string]bool{}
			var empty int
			for i := 0; i < tc.claims; i++ {
				r := <-results
				if r.err != nil {
					if errors.Is(r.err, delegate_jobs.ErrNoQueuedJob) {
						empty++
						continue
					}
					t.Fatalf("claim: %v", r.err)
				}
				if seen[r.id] {
					t.Fatalf("job %q claimed twice", r.id)
				}
				seen[r.id] = true
			}
			if len(seen) != tc.jobs {
				t.Fatalf("claimed %d distinct jobs, want %d", len(seen), tc.jobs)
			}
			if empty != tc.claims-tc.jobs {
				t.Fatalf("empty=%d want %d", empty, tc.claims-tc.jobs)
			}
		})
	}
}

func TestDelegateJobExpireStaleQueuedJobs(t *testing.T) {
	repo, _ := newTestDelegateRepo(t)
	svc := delegate_jobs.NewService(repo).WithQueueTTL(30 * time.Minute)
	ctx := context.Background()
	now := time.Now().UTC()

	stale := &project.DelegateJob{
		ID:        "job-stale",
		Role:      "implementer",
		Provider:  "mock",
		Model:     "m",
		Task:      "old work",
		CreatedAt: now.Add(-45 * time.Minute),
		QueuedAt:  now.Add(-45 * time.Minute),
	}
	fresh := &project.DelegateJob{
		ID:        "job-fresh",
		Role:      "implementer",
		Provider:  "mock",
		Model:     "m",
		Task:      "new work",
		CreatedAt: now.Add(-5 * time.Minute),
	}
	if err := svc.Enqueue(ctx, stale); err != nil {
		t.Fatalf("enqueue stale: %v", err)
	}
	if err := svc.Enqueue(ctx, fresh); err != nil {
		t.Fatalf("enqueue fresh: %v", err)
	}

	claimed, err := svc.Claim(ctx, "worker-1", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if claimed.ID != "job-fresh" {
		t.Fatalf("claimed ID = %q, want job-fresh", claimed.ID)
	}

	expiredJob, err := svc.Get(ctx, "job-stale")
	if err != nil {
		t.Fatalf("get stale: %v", err)
	}
	if expiredJob.State != string(project.DelegateJobExpired) {
		t.Fatalf("stale state = %q, want %q", expiredJob.State, project.DelegateJobExpired)
	}
	if expiredJob.Error != "job expired in queue" {
		t.Fatalf("stale error = %q, want %q", expiredJob.Error, "job expired in queue")
	}
	if expiredJob.FinishedAt.IsZero() {
		t.Fatal("stale finished_at is zero")
	}
}

func TestDelegateJobEnqueueDeduplicatesPendingTicketJob(t *testing.T) {
	repo, _ := newTestDelegateRepo(t)
	svc := delegate_jobs.NewService(repo)
	ctx := context.Background()
	now := time.Now().UTC()

	first := &project.DelegateJob{
		ID:        "job-dup-1",
		Role:      "implementer",
		Provider:  "mock",
		Model:     "m",
		Task:      "implement feature X",
		TicketID:  "wl_ticket_1",
		CreatedAt: now,
	}
	second := &project.DelegateJob{
		ID:        "job-dup-2",
		Role:      "implementer",
		Provider:  "mock",
		Model:     "m",
		Task:      "implement feature X",
		TicketID:  "wl_ticket_1",
		CreatedAt: now.Add(time.Second),
	}

	if err := svc.Enqueue(ctx, first); err != nil {
		t.Fatalf("enqueue first: %v", err)
	}
	if err := svc.Enqueue(ctx, second); err != nil {
		t.Fatalf("enqueue second: %v", err)
	}

	if second.ID != first.ID || second.Seq != first.Seq {
		t.Fatalf("expected deduplicated job %+v, got %+v", first, second)
	}
	n, err := svc.CountQueued(ctx)
	if err != nil || n != 1 {
		t.Fatalf("queued count = %d (err=%v), want 1", n, err)
	}
}

func TestPropertyDelegateJobEnqueueDeduplicationIdempotent(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		repo, cleanup := newTestDelegateRepo(t)
		defer cleanup()
		svc := delegate_jobs.NewService(repo)
		ctx := context.Background()

		role := rapid.SampledFrom([]string{"implementer", "reviewer", "orchestrator"}).Draw(rt, "role")
		task := rapid.StringMatching(`[a-zA-Z0-9 _-]{1,40}`).Draw(rt, "task")
		ticketID := rapid.StringMatching(`wl_[a-f0-9]{4,12}`).Draw(rt, "ticketID")
		repeats := rapid.IntRange(2, 6).Draw(rt, "repeats")

		var firstID string
		var firstSeq int
		for i := 0; i < repeats; i++ {
			job := &project.DelegateJob{
				ID:        "job-" + strconv.Itoa(i),
				Role:      role,
				Provider:  "mock",
				Model:     "m",
				Task:      task,
				TicketID:  ticketID,
				CreatedAt: time.Now().UTC(),
			}
			if err := svc.Enqueue(ctx, job); err != nil {
				rt.Fatalf("enqueue %d: %v", i, err)
			}
			if i == 0 {
				firstID = job.ID
				firstSeq = job.Seq
			} else if job.ID != firstID || job.Seq != firstSeq {
				rt.Fatalf("repeat %d returned ID=%q seq=%d, want ID=%q seq=%d", i, job.ID, job.Seq, firstID, firstSeq)
			}
		}
		n, err := svc.CountQueued(ctx)
		if err != nil || n != 1 {
			rt.Fatalf("queued count = %d (err=%v), want 1", n, err)
		}
	})
}

func TestDelegateJobIdempotencyAndPauseResume(t *testing.T) {
	repo, cleanup := newTestDelegateRepo(t)
	defer cleanup()
	svc := delegate_jobs.NewService(repo)
	ctx := context.Background()

	// 1. Idempotency test with client-supplied key
	job1 := &project.DelegateJob{
		ID:             "job-idemp-1",
		Role:           "implementer",
		Provider:       "mock",
		Model:          "gpt-4",
		Task:           "build feature A",
		IdempotencyKey: "req-key-xyz",
	}
	if err := svc.Enqueue(ctx, job1); err != nil {
		t.Fatalf("enqueue job1: %v", err)
	}

	job2 := &project.DelegateJob{
		ID:             "job-idemp-2", // different ID
		Role:           "implementer",
		Provider:       "mock",
		Model:          "gpt-4",
		Task:           "build feature A",
		IdempotencyKey: "req-key-xyz",
	}
	if err := svc.Enqueue(ctx, job2); err != nil {
		t.Fatalf("enqueue job2: %v", err)
	}
	if job2.ID != "job-idemp-1" {
		t.Fatalf("job2 was not deduplicated: got %s, want job-idemp-1", job2.ID)
	}

	// Reusing the key with a different effective configuration is a conflict,
	// not a silent reuse of the original job.
	conflicting := &project.DelegateJob{
		ID:             "job-idemp-3",
		Role:           "implementer",
		Provider:       "mock",
		Model:          "gpt-5",
		Task:           "build feature A",
		IdempotencyKey: "req-key-xyz",
	}
	if err := svc.Enqueue(ctx, conflicting); !errors.Is(err, delegate_jobs.ErrIdempotencyConflict) {
		t.Fatalf("conflicting enqueue = %v, want ErrIdempotencyConflict", err)
	}

	// 2. Pause in needs_input
	claimed1, err := svc.Claim(ctx, "worker-1", time.Minute)
	if err != nil {
		t.Fatalf("claim job1: %v", err)
	}
	if err := svc.PauseNeedsInput(ctx, leaseOf(claimed1), "Which database should we use?", "lin-1", "step-1"); err != nil {
		t.Fatalf("pause needs input: %v", err)
	}
	fetched, err := svc.Get(ctx, job1.ID)
	if err != nil {
		t.Fatalf("get job: %v", err)
	}
	if fetched.State != string(project.DelegateJobNeedsInput) {
		t.Fatalf("expected state needs_input, got %s", fetched.State)
	}
	if fetched.Question != "Which database should we use?" {
		t.Fatalf("unexpected question: %s", fetched.Question)
	}
	if fetched.ClaimedBy != "" {
		t.Fatalf("expected claimed_by cleared on pause, got %s", fetched.ClaimedBy)
	}

	// 3. Resume with answer
	if err := svc.ResumeWithAnswer(ctx, job1.ID, "Use SQLite."); err != nil {
		t.Fatalf("resume with answer: %v", err)
	}
	resumed, err := svc.Get(ctx, job1.ID)
	if err != nil {
		t.Fatalf("get resumed job: %v", err)
	}
	if resumed.State != string(project.DelegateJobQueued) {
		t.Fatalf("expected state queued after resume, got %s", resumed.State)
	}
	if resumed.UserAnswer != "Use SQLite." {
		t.Fatalf("unexpected user answer: %s", resumed.UserAnswer)
	}

	// 4. Pause in awaiting_review_approval
	claimed1, err = svc.Claim(ctx, "worker-1", time.Minute)
	if err != nil {
		t.Fatalf("reclaim job1: %v", err)
	}
	if err := svc.PauseAwaitingReview(ctx, leaseOf(claimed1), "lin-1", "step-2", "output candidate"); err != nil {
		t.Fatalf("pause awaiting review: %v", err)
	}
	reviewJob, err := svc.Get(ctx, job1.ID)
	if err != nil {
		t.Fatalf("get review job: %v", err)
	}
	if reviewJob.State != string(project.DelegateJobAwaitingReviewApproval) {
		t.Fatalf("expected awaiting_review_approval, got %s", reviewJob.State)
	}
	if reviewJob.Output != "output candidate" {
		t.Fatalf("expected output candidate, got %s", reviewJob.Output)
	}
}

func TestDelegateJobReviewApprovalMigratesLegacyRows(t *testing.T) {
	ctx := t.Context()
	path := newTestDBPath(t)
	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	if err := repo.Enqueue(ctx, &project.DelegateJob{ID: "legacy", Role: "implementer", Task: "old task", Output: "old output"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs DROP COLUMN require_review_approval"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		reopened, err := platsqlite.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		repo = projectsqlite.NewDelegateJobRepositorySQLite(reopened.DB)
		job, err := repo.Get(ctx, "legacy")
		if err != nil || job.Output != "old output" || job.RequireReviewApproval != nil || !job.ReviewApprovalRequired() {
			t.Fatalf("legacy job = %+v, %v", job, err)
		}
		if err := reopened.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDelegateJobProviderFailureAfterOpeningLegacySchema(t *testing.T) {
	ctx := context.Background()
	path := newTestDBPath(t)
	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	job := &project.DelegateJob{ID: "legacy-junie", Role: "implementer", Provider: "junie", Model: "m1", Task: "OK"}
	if err := repo.Enqueue(ctx, job); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("ALTER TABLE delegation_jobs DROP COLUMN result_code"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo = projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	claimed, err := repo.Claim(ctx, "worker", time.Minute)
	if err != nil || claimed.ID != job.ID || claimed.ResultCode != "" {
		t.Fatalf("legacy job after migration: %+v, %v", claimed, err)
	}

	if err := repo.FailProvider(ctx, leaseOf(claimed), "lin-auth", "provider_auth_failed", "Junie could not authenticate", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	failed, err := repo.Get(ctx, job.ID)
	if err != nil || failed.State != "failed" || failed.LineageID != "lin-auth" ||
		failed.ResultCode != "provider_auth_failed" || failed.Error != "Junie could not authenticate" {
		t.Fatalf("persisted failure: %+v, %v", failed, err)
	}
}

func TestConcurrentEnqueueReconcilesTheSameKey(t *testing.T) {
	path := newTestDBPath(t)
	first, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()

	type result struct {
		id  string
		err error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for i, db := range []*platsqlite.DB{first, second} {
		go func() {
			<-start
			// Each request uses a different generated job ID.
			job := &project.DelegateJob{ID: strconv.Itoa(i), Role: "implementer", Provider: "mock", Model: "m", Task: "OK", IdempotencyKey: "one-attempt"}
			err := projectsqlite.NewDelegateJobRepositorySQLite(db.DB).Enqueue(context.Background(), job)
			results <- result{job.ID, err}
		}()
	}
	close(start)
	a, b := <-results, <-results
	if a.err != nil || b.err != nil || a.id != b.id {
		t.Fatalf("concurrent attempts returned %+v and %+v", a, b)
	}
}
