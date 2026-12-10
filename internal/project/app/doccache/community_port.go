package doccache

import (
	"context"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// CommunityStore is the outbound port that persists synthesized community
// findings. Implemented by the bbolt adapter (project_memory/gotchas).
type CommunityStore interface {
	// GetFinding returns the cached finding for query (normalized match),
	// or nil when the question was never answered before.
	GetFinding(ctx context.Context, query string) (*project.CommunityFinding, error)
	// PutFinding persists one finding under its normalized query
	// (insert or overwrite with the best answer).
	PutFinding(ctx context.Context, finding project.CommunityFinding) error
}

// CommunityProvider is the outbound port that searches the community
// (StackOverflow, Reddit) for an answer. Implemented by the community HTTP
// adapter.
type CommunityProvider interface {
	// SearchCommunity returns findings answering query, best first.
	SearchCommunity(ctx context.Context, query string) ([]project.CommunityFinding, error)
}
