package sqlite_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestCollectMatchingDecisionsSanitizesQueryAndFiltersLifecycleStates(t *testing.T) {
	ctx := context.Background()
	db, err := platsqlite.Open(filepath.Join(t.TempDir(), "project.db"), platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open project db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo := projectsqlite.NewProjectRepositorySQLite(db)

	states := []struct {
		id    string
		state project.MemoryState
	}{
		{id: "approved", state: project.MemoryStateApproved},
		{id: "proposed", state: project.MemoryStateProposed},
		{id: "deprecated", state: project.MemoryStateDeprecated},
		{id: "rejected", state: project.MemoryStateRejected},
		{id: "superseded", state: project.MemoryStateSuperseded},
	}
	for _, tc := range states {
		err := repo.PutDecision(ctx, &project.Decision{
			ID: tc.id, Category: project.CategoryDecision, State: tc.state,
			Title: "SQLite FTS lifecycle " + tc.id, Content: "sanitized query candidate",
			Source: project.ProvenanceUser, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		})
		if err != nil {
			t.Fatalf("put %s decision: %v", tc.id, err)
		}
	}

	source := projectsqlite.NewSearchSource(db)
	got, err := source.CollectMatchingDecisions(ctx, `title:sqlite* (FTS5) -broken`, 50)
	if err != nil {
		t.Fatalf("CollectMatchingDecisions with FTS syntax: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("matches = %d, want approved/proposed/deprecated; got %+v", len(got), got)
	}
	seen := map[string]bool{}
	for _, doc := range got {
		seen[doc.ID] = true
		if doc.FTSBM25 == nil || doc.Importance == nil {
			t.Errorf("decision %s is missing raw BM25/ranking metadata", doc.ID)
		}
	}
	for _, id := range []string{"approved", "proposed", "deprecated"} {
		if !seen[id] {
			t.Errorf("missing %s memory from manual search", id)
		}
	}
	if seen["rejected"] || seen["superseded"] {
		t.Fatalf("rejected or superseded memory appeared: %+v", got)
	}

	empty, err := source.CollectMatchingDecisions(ctx, `::: *** ()`, 50)
	if err != nil {
		t.Fatalf("empty sanitized query: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("empty sanitized query returned %d matches, want 0", len(empty))
	}
}

func TestRecordAccessDeduplicatesIDsAndPersistsPayloadAndColumns(t *testing.T) {
	ctx := context.Background()
	db, err := platsqlite.Open(filepath.Join(t.TempDir(), "project.db"), platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo := projectsqlite.NewProjectRepositorySQLite(db)
	if err := repo.PutDecision(ctx, &project.Decision{ID: "remembered", Category: project.CategoryDecision, State: project.MemoryStateApproved, Title: "Batch usage test", Content: "batch usage", Source: project.ProvenanceUser, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := projectsqlite.NewSearchSource(db).RecordAccess(ctx, []string{"remembered", "remembered", "missing"}); err != nil {
		t.Fatal(err)
	}
	var count int
	var raw string
	if err := db.QueryRowContext(ctx, "SELECT access_count, payload FROM project_decisions WHERE id = ?", "remembered").Scan(&count, &raw); err != nil {
		t.Fatal(err)
	}
	var decision project.Decision
	if err := json.Unmarshal([]byte(raw), &decision); err != nil {
		t.Fatal(err)
	}
	if count != 1 || decision.AccessCount != 1 || decision.LastAccessedAt == nil {
		t.Fatalf("column/payload usage mismatch: count=%d payload=%+v", count, decision)
	}
}

func TestCollectMatchingDecisionsPreservesNeedsReview(t *testing.T) {
	ctx := context.Background()
	db, err := platsqlite.Open(filepath.Join(t.TempDir(), "project.db"), platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo := projectsqlite.NewProjectRepositorySQLite(db)
	if err := repo.PutDecision(ctx, &project.Decision{
		ID: "pending-review", Category: project.CategoryConvention, State: project.MemoryStateApproved,
		NeedsReview: true, Title: "Migration review marker", Content: "must not enter recall",
		Source: project.ProvenanceUser, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	docs, err := projectsqlite.NewSearchSource(db).CollectMatchingDecisions(ctx, "migration review", 50)
	if err != nil {
		t.Fatalf("CollectMatchingDecisions: %v", err)
	}
	if len(docs) != 1 || !docs[0].NeedsReview {
		t.Fatalf("docs = %+v; want one result with NeedsReview=true", docs)
	}
}

func TestCollectMatchingDecisionsUsesDefaultCandidateLimit(t *testing.T) {
	ctx := context.Background()
	db, err := platsqlite.Open(filepath.Join(t.TempDir(), "project.db"), platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open project db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo := projectsqlite.NewProjectRepositorySQLite(db)
	for i := 0; i < 55; i++ {
		err := repo.PutDecision(ctx, &project.Decision{
			ID:       "limit-" + time.Unix(int64(i), 0).UTC().Format("150405"),
			Category: project.CategoryDecision, State: project.MemoryStateApproved,
			Title: "bounded candidate search", Content: "limit test", Source: project.ProvenanceUser,
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		})
		if err != nil {
			t.Fatalf("put decision %d: %v", i, err)
		}
	}
	got, err := projectsqlite.NewSearchSource(db).CollectMatchingDecisions(ctx, "bounded", 0)
	if err != nil {
		t.Fatalf("CollectMatchingDecisions: %v", err)
	}
	if len(got) != 50 {
		t.Fatalf("default candidates = %d, want 50", len(got))
	}
}

func TestCollectSearchCandidatesBoundsWorkLogs(t *testing.T) {
	ctx := context.Background()
	db, err := platsqlite.Open(filepath.Join(t.TempDir(), "project.db"), platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open project db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo := projectsqlite.NewProjectRepositorySQLite(db)
	for i := 0; i < 60; i++ {
		entry := &project.WorkLogEntry{
			ID: fmt.Sprintf("work-%02d", i), Kind: project.WorkKindNote,
			Title: fmt.Sprintf("Bounded SQLite note %02d", i), Body: "bounded work log candidate",
			Status: project.WorkStatusDone, CreatedAt: time.Unix(int64(i), 0).UTC(),
		}
		if _, err := repo.AppendWorkEntry(ctx, entry); err != nil {
			t.Fatalf("append work log %d: %v", i, err)
		}
	}
	got, err := projectsqlite.NewSearchSource(db).CollectSearchCandidates(ctx, "bounded", 7)
	if err != nil {
		t.Fatalf("CollectSearchCandidates: %v", err)
	}
	if len(got) != 7 {
		t.Fatalf("work log candidates = %d, want bounded limit 7", len(got))
	}
	if got[0].ID != "work-59" {
		t.Fatalf("first work log = %q, want newest seq work-59", got[0].ID)
	}
}
