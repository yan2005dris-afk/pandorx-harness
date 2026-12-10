package knowledge

import (
	"context"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/relations"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// SearchResult represents a result from free-text search over knowledge documents or findings.
type SearchResult struct {
	ID             string                   `json:"id"`
	Title          string                   `json:"title"`
	Content        string                   `json:"content"`
	SourceURL      string                   `json:"source_url,omitempty"`
	Source         string                   `json:"source"` // "doc" | "gotcha" | "community"
	Score          float64                  `json:"score"`
	Tags           []string                 `json:"tags,omitempty"`
	SupersededBy   string                   `json:"superseded_by,omitempty"`
	RelatedRecords []relations.LinkedRecord `json:"related_records,omitempty"`
}

// KnowledgeStore defines persistence operations for knowledge findings and project decisions.
type KnowledgeStore interface {
	// PutFinding stores or updates a community finding in the global knowledge base.
	// Returns true if an existing entry was replaced/updated.
	PutFinding(ctx context.Context, finding project.CommunityFinding) (updated bool, err error)

	// PutDecision stores or updates a project decision in the project workspace database.
	// Returns true if an existing entry was replaced/updated.
	PutDecision(ctx context.Context, decision project.Decision) (updated bool, err error)

	// SearchFree performs free text search across stored knowledge documents and findings.
	SearchFree(ctx context.Context, query string, limit int) ([]SearchResult, error)

	// ReindexKnowledge fills the embedding vector of every stored document
	// and reports what happened. A failure returns the counts reached so
	// far together with the error: a total failure is never reported as
	// an empty success.
	ReindexKnowledge(ctx context.Context) (project.ReindexResult, error)

	// SyncPractice stores or skips a practice guideline idempotently.
	// Returns (stored, updated, error).
	SyncPractice(ctx context.Context, p project.PracticeItem) (stored bool, updated bool, err error)
}
