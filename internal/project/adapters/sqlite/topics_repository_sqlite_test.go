package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestTopicsRepositorySQLite(t *testing.T) {
	dir := t.TempDir()
	db, err := sqlite.Open(filepath.Join(dir, "knowledge.db"), sqlite.ScopeKnowledge)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	ctx := context.Background()

	// Seed only knowledge_topics (knowledge_subtopics excluded per ADR 0023)
	const insertTopicSQL = `
INSERT OR IGNORE INTO knowledge_topics (id, name, slug, category, description, created_at)
VALUES ('topic-go', 'Go', 'go', 'language', 'The Go programming language', CURRENT_TIMESTAMP);
`
	if _, err := db.ExecContext(ctx, insertTopicSQL); err != nil {
		t.Fatalf("insert topic failed: %v", err)
	}

	repo := projectsqlite.NewTopicsRepositorySQLite(db)

	t.Run("ListTopics returns all seeded topics", func(t *testing.T) {
		topics, err := repo.ListTopics(ctx)
		if err != nil {
			t.Fatalf("ListTopics failed: %v", err)
		}
		if len(topics) < 1 {
			t.Fatalf("expected at least 1 topic, got %d", len(topics))
		}

		foundGo := false
		for _, t := range topics {
			if t.Slug == "go" {
				foundGo = true
				break
			}
		}
		if !foundGo {
			t.Fatal("expected to find 'go' topic")
		}
	})

	t.Run("GetTopicWithSubtopics_by_slug returns topic without subtopics", func(t *testing.T) {
		topic, err := repo.GetTopicWithSubtopics(ctx, "go")
		if err != nil {
			t.Fatalf("GetTopicWithSubtopics failed: %v", err)
		}
		if topic == nil {
			t.Fatal("expected a topic")
		}
		if topic.Topic.Slug != "go" {
			t.Fatalf("expected slug 'go', got %q", topic.Topic.Slug)
		}
		// Subtopics list should be empty since knowledge_subtopics is excluded
		if len(topic.Subtopics) != 0 {
			t.Fatalf("expected 0 subtopics, got %d", len(topic.Subtopics))
		}
	})

	t.Run("GetTopicWithSubtopics_non-existent_returns_nil", func(t *testing.T) {
		topic, err := repo.GetTopicWithSubtopics(ctx, "non-existent")
		if err != nil {
			t.Fatalf("GetTopicWithSubtopics failed: %v", err)
		}
		if topic != nil {
			t.Fatalf("expected nil, got %v", topic)
		}
	})
}
