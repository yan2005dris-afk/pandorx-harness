package knowledge_test

import (
	"context"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/knowledge"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

func TestSeedBuiltinKnowledge(t *testing.T) {
	db, err := sqlite.Open(":memory:", sqlite.ScopeKnowledge)
	if err != nil {
		t.Fatalf("Open(:memory:): %v", err)
	}
	defer db.Close()

	ctx := context.Background()

	// 1. Initial seed execution
	if err := knowledge.SeedBuiltinKnowledge(ctx, db.DB); err != nil {
		t.Fatalf("first seed failed: %v", err)
	}

	// Verify required topics exist (Go, TypeScript, Python, Docker, Git)
	requiredTopics := []string{"go", "typescript", "python", "docker", "git"}
	for _, slug := range requiredTopics {
		var count int
		err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM knowledge_topics WHERE slug = ?", slug).Scan(&count)
		if err != nil {
			t.Fatalf("query topic %q: %v", slug, err)
		}
		if count != 1 {
			t.Errorf("expected topic %q count = 1, got %d", slug, count)
		}
	}

	// Verify go project-structure subtopic exists
	var goProjectStructureCount int
	if err := db.QueryRowContext(
		ctx,
		"SELECT COUNT(*) FROM knowledge_subtopics WHERE id = ? AND topic_id = ? AND slug = ?",
		"subtopic-go-project-structure", "topic-go", "project-structure",
	).Scan(&goProjectStructureCount); err != nil {
		t.Fatalf("query go project-structure subtopic: %v", err)
	}
	if goProjectStructureCount != 1 {
		t.Errorf("expected subtopic-go-project-structure count = 1, got %d", goProjectStructureCount)
	}

	// Verify subtopics were inserted
	var subtopicCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM knowledge_subtopics;").Scan(&subtopicCount); err != nil {
		t.Fatalf("query subtopics count: %v", err)
	}
	if subtopicCount == 0 {
		t.Errorf("expected subtopics to be seeded, got 0")
	}

	// Verify curated builtin knowledge items were inserted with verifiable source_url
	expectedItems := knowledge.BuiltinSeedItems()
	if len(expectedItems) == 0 {
		t.Fatalf("expected non-empty BuiltinSeedItems()")
	}
	var itemCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM knowledge_items WHERE kind = 'practice';").Scan(&itemCount); err != nil {
		t.Fatalf("query knowledge_items count: %v", err)
	}
	if itemCount != len(expectedItems) {
		t.Errorf("expected %d seeded knowledge_items, got %d", len(expectedItems), itemCount)
	}
	for _, item := range expectedItems {
		var srcURL string
		if err := db.QueryRowContext(ctx, "SELECT source_url FROM knowledge_items WHERE id = ?", item.ID).Scan(&srcURL); err != nil {
			t.Fatalf("query knowledge_item %q: %v", item.ID, err)
		}
		if !strings.HasPrefix(srcURL, "https://") {
			t.Errorf("expected verifiable https:// source_url for %q, got %q", item.ID, srcURL)
		}
	}

	// 2. Second seed execution (idempotency check)
	if err := knowledge.SeedBuiltinKnowledge(ctx, db.DB); err != nil {
		t.Fatalf("second seed failed: %v", err)
	}

	var topicCountAfter int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM knowledge_topics;").Scan(&topicCountAfter); err != nil {
		t.Fatalf("query topics count after second seed: %v", err)
	}
	if topicCountAfter != len(requiredTopics) {
		t.Errorf("expected %d topics after second seed, got %d", len(requiredTopics), topicCountAfter)
	}

	var subtopicCountAfter int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM knowledge_subtopics;").Scan(&subtopicCountAfter); err != nil {
		t.Fatalf("query subtopics count after second seed: %v", err)
	}
	if subtopicCountAfter != subtopicCount {
		t.Errorf("expected subtopic count to remain %d, got %d", subtopicCount, subtopicCountAfter)
	}

	var itemCountAfter int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM knowledge_items WHERE kind = 'practice';").Scan(&itemCountAfter); err != nil {
		t.Fatalf("query knowledge_items count after second seed: %v", err)
	}
	if itemCountAfter != itemCount {
		t.Errorf("expected knowledge_items count to remain %d, got %d", itemCount, itemCountAfter)
	}

	// 3. Offline FTS5 search verification (no network, no Context7)
	store := knowledge.NewKnowledgeStoreSQLite(db, nil)
	for _, tc := range []struct {
		query  string
		wantID string
	}{
		{query: "go project structure", wantID: "practice:go:project-structure-packages"},
		{query: "hexagonal go", wantID: "practice:go:project-structure-hexagonal"},
		{query: "archetypes cli desktop", wantID: "practice:go:project-structure-archetypes"},
	} {
		results, err := store.SearchFree(ctx, tc.query, 5)
		if err != nil {
			t.Fatalf("SearchFree(%q) error: %v", tc.query, err)
		}
		if len(results) == 0 {
			t.Fatalf("SearchFree(%q) returned 0 results, want match including %q", tc.query, tc.wantID)
		}
		found := false
		for _, r := range results {
			if r.ID == tc.wantID {
				found = true
				if r.SourceURL == "" {
					t.Errorf("SearchFree(%q) result %q missing SourceURL", tc.query, r.ID)
				}
			}
		}
		if !found {
			t.Errorf("SearchFree(%q) did not include expected item %q (got %d results)", tc.query, tc.wantID, len(results))
		}
	}
}
