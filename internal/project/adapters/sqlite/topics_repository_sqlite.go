package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/knowledge"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// TopicsRepositorySQLite implements knowledge.TopicsRepository over SQLite.
type TopicsRepositorySQLite struct {
	db *platsqlite.DB
}

var _ knowledge.TopicsRepository = (*TopicsRepositorySQLite)(nil)

// NewTopicsRepositorySQLite returns a new TopicsRepositorySQLite backed by db.
func NewTopicsRepositorySQLite(db *platsqlite.DB) *TopicsRepositorySQLite {
	return &TopicsRepositorySQLite{db: db}
}

// ListTopics returns all topics sorted by name.
func (r *TopicsRepositorySQLite) ListTopics(ctx context.Context) ([]knowledge.Topic, error) {
	if r.db == nil {
		return nil, fmt.Errorf("topics repository sqlite: db is not open")
	}

	const query = `
SELECT id, name, slug, category, description, created_at
FROM knowledge_topics
ORDER BY name ASC;
`
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("topics repository sqlite: query topics: %w", err)
	}
	defer rows.Close()

	var topics []knowledge.Topic
	for rows.Next() {
		var t knowledge.Topic
		var desc sql.NullString
		if err := rows.Scan(&t.ID, &t.Name, &t.Slug, &t.Category, &desc, &t.CreatedAt); err != nil {
			return nil, fmt.Errorf("topics repository sqlite: scan topic: %w", err)
		}
		if desc.Valid {
			t.Description = desc.String
		}
		topics = append(topics, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("topics repository sqlite: iterate topics: %w", err)
	}

	if topics == nil {
		topics = []knowledge.Topic{}
	}
	return topics, nil
}

// GetTopicWithSubtopics retrieves a single topic and its subtopics by slug or id.
// Note: knowledge_subtopics table is excluded from knowledge scope per ADR 0023.
// Subtopics will be empty; use ListTopics for basic topic queries.
func (r *TopicsRepositorySQLite) GetTopicWithSubtopics(ctx context.Context, slugOrID string) (*knowledge.TopicWithSubtopics, error) {
	if r.db == nil {
		return nil, fmt.Errorf("topics repository sqlite: db is not open")
	}

	const queryTopic = `
SELECT id, name, slug, category, description, created_at
FROM knowledge_topics
WHERE slug = ? OR id = ?
LIMIT 1;
`
	var t knowledge.Topic
	var desc sql.NullString
	err := r.db.QueryRowContext(ctx, queryTopic, slugOrID, slugOrID).Scan(
		&t.ID, &t.Name, &t.Slug, &t.Category, &desc, &t.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("topics repository sqlite: query topic %q: %w", slugOrID, err)
	}
	if desc.Valid {
		t.Description = desc.String
	}

	// knowledge_subtopics is excluded per ADR 0023; return empty subtopics
	subtopics := []knowledge.Subtopic{}

	return &knowledge.TopicWithSubtopics{
		Topic:     t,
		Subtopics: subtopics,
	}, nil
}

// InsertTopic inserts a new topic into the database.
func (r *TopicsRepositorySQLite) InsertTopic(ctx context.Context, topic knowledge.Topic) error {
	if r.db == nil {
		return fmt.Errorf("topics repository sqlite: db is not open")
	}
	if topic.ID == "" {
		topic.ID = "topic-" + topic.Slug
	}
	if topic.CreatedAt.IsZero() {
		topic.CreatedAt = time.Now().UTC()
	}

	const query = `
INSERT INTO knowledge_topics (id, name, slug, category, description, created_at)
VALUES (?, ?, ?, ?, ?, ?);
`
	_, err := r.db.ExecContext(ctx, query, topic.ID, topic.Name, topic.Slug, topic.Category, topic.Description, topic.CreatedAt)
	if err != nil {
		return fmt.Errorf("topics repository sqlite: insert topic %q: %w", topic.Slug, err)
	}
	return nil
}

// InsertSubtopic inserts a new subtopic into the database.
func (r *TopicsRepositorySQLite) InsertSubtopic(ctx context.Context, subtopic knowledge.Subtopic) error {
	if r.db == nil {
		return fmt.Errorf("topics repository sqlite: db is not open")
	}
	if subtopic.ID == "" {
		subtopic.ID = fmt.Sprintf("subtopic-%s-%s", subtopic.TopicID, subtopic.Slug)
	}
	if subtopic.CreatedAt.IsZero() {
		subtopic.CreatedAt = time.Now().UTC()
	}

	const query = `
INSERT INTO knowledge_subtopics (id, topic_id, name, slug, summary, created_at)
VALUES (?, ?, ?, ?, ?, ?);
`
	_, err := r.db.ExecContext(ctx, query, subtopic.ID, subtopic.TopicID, subtopic.Name, subtopic.Slug, subtopic.Summary, subtopic.CreatedAt)
	if err != nil {
		return fmt.Errorf("topics repository sqlite: insert subtopic %q: %w", subtopic.Slug, err)
	}
	return nil
}
