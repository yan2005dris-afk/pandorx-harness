package sqlite_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func openGroupRepository(t *testing.T, path string) (*platsqlite.DB, *projectsqlite.DelegateJobRepositorySQLite) {
	t.Helper()
	db, err := platsqlite.Open(path, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
}

func TestGroupedJobEventsResumeAcrossStateChangesAndDatabaseReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "groups.db")
	db, repo := openGroupRepository(t, path)
	authorizeReviews := true
	job := &project.DelegateJob{
		ID: "job-1", GroupID: "group-1", AuthorizePRReview: &authorizeReviews,
		Role: "implementer", Provider: "mock", Model: "m", Task: "fix issue 1", TicketID: "issue-1",
		CreatedAt: time.Now().UTC(),
	}
	if err := repo.Enqueue(ctx, job); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close before reopen: %v", err)
	}
	db, repo = openGroupRepository(t, path)

	group, err := repo.Group(ctx, "group-1")
	if err != nil {
		t.Fatalf("load group: %v", err)
	}
	if !group.AuthorizePRReview {
		t.Fatal("PR review authorization was not persisted")
	}
	jobs, err := repo.ListGroup(ctx, "group-1")
	if err != nil || len(jobs) != 1 || jobs[0].ID != "job-1" {
		t.Fatalf("group jobs = %+v, %v", jobs, err)
	}

	initial, err := repo.ListGroupEvents(ctx, "group-1", 0, 100)
	if err != nil {
		t.Fatalf("load initial events: %v", err)
	}
	if len(initial) != 1 || initial[0].State != string(project.DelegateJobQueued) || initial[0].TicketID != "issue-1" {
		t.Fatalf("initial events = %+v", initial)
	}
	cursor := initial[0].Cursor

	claimed, err := repo.Claim(ctx, "worker-1", time.Minute)
	if err != nil || claimed.ID != job.ID {
		t.Fatalf("claim = %+v, %v", claimed, err)
	}
	if err := repo.Complete(ctx, leaseOf(claimed), "lin-1", "step-1", "done", time.Now().UTC()); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close after state changes: %v", err)
	}
	_, repo = openGroupRepository(t, path)
	resumed, err := repo.ListGroupEvents(ctx, "group-1", cursor, 100)
	if err != nil {
		t.Fatalf("resume events: %v", err)
	}
	if len(resumed) != 2 || resumed[0].State != string(project.DelegateJobRunning) || resumed[1].State != string(project.DelegateJobDone) || resumed[1].LineageID != "lin-1" {
		t.Fatalf("resumed events = %+v", resumed)
	}
}

func TestPRPublishedEventDeduplicatesByRepositoryPullRequestAndSHA(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "pr-events.db")
	db, repo := openGroupRepository(t, path)
	authorizeReviews := true
	if err := repo.Enqueue(ctx, &project.DelegateJob{
		ID: "job-1", GroupID: "group-1", AuthorizePRReview: &authorizeReviews,
		Role: "implementer", Provider: "mock", Model: "m", Task: "fix issue 1",
	}); err != nil {
		t.Fatalf("enqueue group job: %v", err)
	}

	event := project.PRPublishedEvent{
		GroupID: "group-1", Repository: "yan2005dris-afk/pandorx", Number: 468,
		SHA: "0123456789abcdef0123456789abcdef01234567",
	}
	created, err := repo.RecordPRPublished(ctx, event)
	if err != nil || !created {
		t.Fatalf("record initial PR event = created %t, %v; want true", created, err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close before PR dedupe retry: %v", err)
	}
	_, repo = openGroupRepository(t, path)
	for i, wantNew := range []bool{false} {
		created, err := repo.RecordPRPublished(ctx, event)
		if err != nil || created != wantNew {
			t.Fatalf("record attempt %d = created %t, %v; want %t", i+1, created, err, wantNew)
		}
	}
	events, err := repo.ListGroupEvents(ctx, "group-1", 0, 100)
	if err != nil {
		t.Fatalf("load group events: %v", err)
	}
	var published int
	for _, event := range events {
		if event.Kind == project.GroupEventPRPublished {
			published++
			if event.Repository != "yan2005dris-afk/pandorx" || event.PRNumber != 468 || event.PRSHA != "0123456789abcdef0123456789abcdef01234567" {
				t.Fatalf("published event = %+v", event)
			}
		}
	}
	if published != 1 {
		t.Fatalf("published events = %d, want 1; events=%+v", published, events)
	}
}

func TestConcurrentPRPublishedEventsAreNotLostOrDuplicated(t *testing.T) {
	ctx := context.Background()
	_, repo := openGroupRepository(t, filepath.Join(t.TempDir(), "concurrent-prs.db"))
	authorizeReviews := true
	if err := repo.Enqueue(ctx, &project.DelegateJob{
		ID: "job-1", GroupID: "group-concurrent", AuthorizePRReview: &authorizeReviews,
		Role: "implementer", Provider: "mock", Model: "m", Task: "work",
	}); err != nil {
		t.Fatalf("enqueue group job: %v", err)
	}
	const pullRequests = 3
	const retriesPerPullRequest = 5
	var wg sync.WaitGroup
	results := make(chan struct {
		created bool
		err     error
	}, pullRequests*retriesPerPullRequest)
	for number := 1; number <= pullRequests; number++ {
		event := project.PRPublishedEvent{
			GroupID: "group-concurrent", Repository: "owner/repo", Number: number,
			SHA: fmt.Sprintf("%040x", number),
		}
		for range retriesPerPullRequest {
			wg.Add(1)
			go func(event project.PRPublishedEvent) {
				defer wg.Done()
				created, err := repo.RecordPRPublished(ctx, event)
				results <- struct {
					created bool
					err     error
				}{created: created, err: err}
			}(event)
		}
	}
	wg.Wait()
	close(results)
	createdEvents := 0
	for result := range results {
		if result.err != nil {
			t.Fatalf("record concurrent PR event: %v", result.err)
		}
		if result.created {
			createdEvents++
		}
	}
	if createdEvents != pullRequests {
		t.Fatalf("created PR events = %d, want %d", createdEvents, pullRequests)
	}
	events, err := repo.ListGroupEvents(ctx, "group-concurrent", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var published int
	for _, event := range events {
		if event.Kind == project.GroupEventPRPublished {
			published++
		}
	}
	if published != pullRequests {
		t.Fatalf("published group events = %d, want %d", published, pullRequests)
	}
}

func TestGroupReviewAuthorizationIsExplicitAndImmutable(t *testing.T) {
	ctx := context.Background()
	_, repo := openGroupRepository(t, filepath.Join(t.TempDir(), "auth.db"))
	authorize := true
	if err := repo.Enqueue(ctx, &project.DelegateJob{
		ID: "job-1", GroupID: "group-1", AuthorizePRReview: &authorize,
		Role: "implementer", Provider: "mock", Model: "m", Task: "first",
	}); err != nil {
		t.Fatalf("enqueue authorized group: %v", err)
	}
	if err := repo.Enqueue(ctx, &project.DelegateJob{
		ID: "job-2", GroupID: "group-1", Role: "implementer", Provider: "mock", Model: "m", Task: "second",
	}); err != nil {
		t.Fatalf("enqueue job inheriting group authorization: %v", err)
	}
	revoke := false
	if err := repo.Enqueue(ctx, &project.DelegateJob{
		ID: "job-3", GroupID: "group-1", AuthorizePRReview: &revoke,
		Role: "implementer", Provider: "mock", Model: "m", Task: "third",
	}); err == nil {
		t.Fatal("expected changing the group's review authorization to fail")
	}
}

func TestFailedGroupEnqueueDoesNotPersistOrphanAuthorization(t *testing.T) {
	ctx := context.Background()
	_, repo := openGroupRepository(t, filepath.Join(t.TempDir(), "orphan-group.db"))
	if err := repo.Enqueue(ctx, &project.DelegateJob{
		ID: "job-duplicate", Role: "implementer", Provider: "mock", Model: "m", Task: "first",
	}); err != nil {
		t.Fatalf("enqueue initial job: %v", err)
	}
	authorizeReviews := true
	if err := repo.Enqueue(ctx, &project.DelegateJob{
		ID: "job-duplicate", GroupID: "group-orphan", AuthorizePRReview: &authorizeReviews,
		Role: "implementer", Provider: "mock", Model: "m", Task: "second",
	}); err == nil {
		t.Fatal("expected duplicate job id to fail")
	}
	if _, err := repo.Group(ctx, "group-orphan"); !errors.Is(err, delegate_jobs.ErrGroupNotFound) {
		t.Fatalf("failed enqueue persisted a group: %v", err)
	}
}
