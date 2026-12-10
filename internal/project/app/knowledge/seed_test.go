package knowledge_test

import (
	"context"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/knowledge"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestSeedBuiltinKnowledge(t *testing.T) {
	db, err := platsqlite.Open(":memory:", platsqlite.ScopeKnowledge)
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

	// Verify subtopics were inserted
	var subtopicCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM knowledge_subtopics;").Scan(&subtopicCount); err != nil {
		t.Fatalf("query subtopics count: %v", err)
	}
	if subtopicCount == 0 {
		t.Errorf("expected subtopics to be seeded, got 0")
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
}
