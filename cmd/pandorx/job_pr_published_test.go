package main

import (
	"context"
	"path/filepath"
	"testing"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestHandlePRPublishedRequiresExplicitGroupAuthorization(t *testing.T) {
	ctx := context.Background()
	db, err := platsqlite.Open(filepath.Join(t.TempDir(), "pr-published.db"), platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	if err := repo.Enqueue(ctx, &project.DelegateJob{
		ID: "job-1", GroupID: "group-no-review", Role: "implementer", Provider: "mock", Model: "m", Task: "work",
	}); err != nil {
		t.Fatal(err)
	}
	dispatched := false
	result, err := handlePRPublished(ctx, repo, project.PRPublishedEvent{
		GroupID: "group-no-review", Repository: "owner/repo", Number: 12,
		SHA: "0123456789abcdef0123456789abcdef01234567",
	}, func(context.Context, string, string, string) (string, error) {
		dispatched = true
		return "", nil
	})
	if err != nil {
		t.Fatalf("handle PR event: %v", err)
	}
	if dispatched || result.AutoReviewAuthorized || !result.ManualApprovalRequired || !result.EventCreated {
		t.Fatalf("unauthorized PR result = %+v, dispatched=%t", result, dispatched)
	}
	if _, err := repo.ListGroupEvents(ctx, "group-no-review", 0, 10); err != nil {
		t.Fatalf("PR event was not persisted: %v", err)
	}
}

func TestHandlePRPublishedUsesStableDispatchKeyAndDeduplicatesEvent(t *testing.T) {
	ctx := context.Background()
	db, err := platsqlite.Open(filepath.Join(t.TempDir(), "pr-published.db"), platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	authorize := true
	if err := repo.Enqueue(ctx, &project.DelegateJob{
		ID: "job-1", GroupID: "group-review", AuthorizePRReview: &authorize,
		Role: "implementer", Provider: "mock", Model: "m", Task: "work",
	}); err != nil {
		t.Fatal(err)
	}
	event := project.PRPublishedEvent{
		GroupID: "group-review", Repository: "owner/repo", Number: 468,
		SHA: "abcdef0123456789abcdef0123456789abcdef01",
	}
	var gotKeys []string
	dispatch := func(_ context.Context, groupID, key, task string) (string, error) {
		if groupID != event.GroupID || task == "" {
			t.Fatalf("dispatch group=%q task=%q", groupID, task)
		}
		gotKeys = append(gotKeys, key)
		return "review-job-1", nil
	}
	first, err := handlePRPublished(ctx, repo, event, dispatch)
	if err != nil {
		t.Fatalf("first event: %v", err)
	}
	second, err := handlePRPublished(ctx, repo, event, dispatch)
	if err != nil {
		t.Fatalf("duplicate event: %v", err)
	}
	if !first.AutoReviewAuthorized || !first.EventCreated || second.EventCreated || first.ReviewJobID != "review-job-1" || second.ReviewJobID != first.ReviewJobID {
		t.Fatalf("PR results = first %+v, second %+v", first, second)
	}
	if len(gotKeys) != 2 || gotKeys[0] == "" || gotKeys[0] != gotKeys[1] {
		t.Fatalf("dispatch idempotency keys = %v", gotKeys)
	}
	events, err := repo.ListGroupEvents(ctx, event.GroupID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	var published int
	for _, event := range events {
		if event.Kind == project.GroupEventPRPublished {
			published++
		}
	}
	if published != 1 {
		t.Fatalf("published events = %d, want 1", published)
	}
}

func TestHandlePRPublishedFromOtherGroupKeepsOriginalReview(t *testing.T) {
	ctx := context.Background()
	db, err := platsqlite.Open(filepath.Join(t.TempDir(), "pr-published.db"), platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	authorize := true
	for _, group := range []string{"group-a", "group-b"} {
		if err := repo.Enqueue(ctx, &project.DelegateJob{
			ID: "job-" + group, GroupID: group, AuthorizePRReview: &authorize,
			Role: "implementer", Provider: "mock", Model: "m", Task: "work",
		}); err != nil {
			t.Fatal(err)
		}
	}
	event := project.PRPublishedEvent{
		GroupID: "group-a", Repository: "owner/repo", Number: 7,
		SHA: "abcdef0123456789abcdef0123456789abcdef01",
	}
	var dispatchedGroups []string
	dispatch := func(_ context.Context, groupID, _, _ string) (string, error) {
		dispatchedGroups = append(dispatchedGroups, groupID)
		return "review-" + groupID, nil
	}
	if _, err := handlePRPublished(ctx, repo, event, dispatch); err != nil {
		t.Fatalf("first group: %v", err)
	}
	event.GroupID = "group-b"
	second, err := handlePRPublished(ctx, repo, event, dispatch)
	if err != nil {
		t.Fatalf("second group must not fail: %v", err)
	}
	if second.EventCreated || second.ReviewJobID != "" || second.OwnerGroupID != "group-a" || second.Notice == "" {
		t.Fatalf("second group result = %+v", second)
	}
	if len(dispatchedGroups) != 1 || dispatchedGroups[0] != "group-a" {
		t.Fatalf("dispatched groups = %v, want only group-a", dispatchedGroups)
	}
}
