package knowledge

import (
	"strings"
	"time"
)

// Topic represents a primary technology or knowledge area.
type Topic struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Category    string    `json:"category"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
}

// Subtopic represents a specialized concept or area under a Topic.
type Subtopic struct {
	ID        string    `json:"id"`
	TopicID   string    `json:"topic_id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	Summary   string    `json:"summary"`
	CreatedAt time.Time `json:"created_at"`
}

// TopicWithSubtopics couples a Topic with all its corresponding Subtopics.
type TopicWithSubtopics struct {
	Topic
	Subtopics []Subtopic `json:"subtopics"`
}

// NormalizeSlug standardizes slugs for topics and subtopics.
func NormalizeSlug(s string) string {
	return slugify(strings.TrimSpace(s))
}
