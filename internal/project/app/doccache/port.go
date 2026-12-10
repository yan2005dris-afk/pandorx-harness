// Package doccache holds the use case that syncs and serves cached
// technology documentation, and the ports it consumes.
package doccache

import (
	"context"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// DocStore is the outbound port that persists cached documentation.
// Implemented by the bbolt adapter; never by the domain.
type DocStore interface {
	// GetDoc returns the cached documentation for libraryID, or nil when absent.
	GetDoc(ctx context.Context, libraryID string) (*project.TechDoc, error)
	// PutDoc persists one cached documentation entry (insert or overwrite).
	PutDoc(ctx context.Context, doc project.TechDoc) error
	// ListDocs returns the lightweight index of every cached technology.
	ListDocs(ctx context.Context) ([]project.TechDocRef, error)
}

// DocProvider is the outbound port that fetches fresh documentation from an
// external source (e.g. Context7). Implemented by the HTTP adapter.
type DocProvider interface {
	// ResolveAndFetch resolves the canonical library ID for techName and
	// returns its documentation.
	ResolveAndFetch(ctx context.Context, techName string) (*project.TechDoc, error)
}
