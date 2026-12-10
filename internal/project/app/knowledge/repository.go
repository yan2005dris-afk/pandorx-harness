package knowledge

import (
	"context"
)

// TopicsRepository defines the storage operations for relational topics and subtopics.
type TopicsRepository interface {
	// ListTopics returns all registered topics sorted by name.
	ListTopics(ctx context.Context) ([]Topic, error)

	// GetTopicWithSubtopics retrieves a single topic along with all its associated subtopics by slug or ID.
	GetTopicWithSubtopics(ctx context.Context, slugOrID string) (*TopicWithSubtopics, error)

	// InsertTopic creates a new topic. Returns error if slug already exists.
	InsertTopic(ctx context.Context, topic Topic) error

	// InsertSubtopic creates a new subtopic under a topic.
	InsertSubtopic(ctx context.Context, subtopic Subtopic) error
}
