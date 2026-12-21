package knowledge

import (
	"context"
)

// DocStore is the outbound port that persists cached documentation.
// Implemented by the bbolt adapter; never by the domain.
type DocStore interface {
	// GetDoc returns the cached documentation for libraryID, or nil when absent.
	GetDoc(ctx context.Context, libraryID string) (*TechDoc, error)
	// PutDoc persists one cached documentation entry (insert or overwrite).
	PutDoc(ctx context.Context, doc TechDoc) error
	// ListDocs returns the lightweight index of every cached technology.
	ListDocs(ctx context.Context) ([]TechDocRef, error)
}

// DocProvider is the outbound port that fetches fresh documentation from an
// external source (e.g. Context7). Implemented by the HTTP adapter.
type DocProvider interface {
	// ResolveAndFetch resolves the canonical library ID for techName and
	// returns its documentation.
	ResolveAndFetch(ctx context.Context, techName string) (*TechDoc, error)
}
