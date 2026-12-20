package knowledge

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"time"
)

// TechDoc is one cached documentation entry for a technology version, served
// to the Planner/Implementer without re-spending Context7 quota.
type TechDoc struct {
	// LibraryID is the canonical identifier (e.g. "/go.etcd.io/bbolt").
	LibraryID string `json:"library_id" yaml:"library_id"`
	// Technology is the clean name (e.g. "bbolt").
	Technology string `json:"technology" yaml:"technology"`
	// Version is the version the doc was fetched for, if known.
	Version string `json:"version,omitempty" yaml:"version,omitempty"`
	// Content is the documentation markdown/snippets as fetched.
	Content string `json:"content" yaml:"content"`
	// CachedAt is when the doc was fetched and stored.
	CachedAt time.Time `json:"cached_at" yaml:"cached_at"`
	// Hash is the sha256 of LibraryID+Version+Content, filled by ComputeHash.
	Hash string `json:"hash,omitempty" yaml:"hash,omitempty"`
	// Vector is the embedding of Title+Content, filled by explicit
	// reindexing. Empty means not indexed yet: search stays on BM25.
	// The hash never covers the vector: reindexing must not invalidate it.
	Vector []float32 `json:"vector,omitempty" yaml:"vector,omitempty"`
}

// TechDocRef is the lightweight index row for one cached technology.
type TechDocRef struct {
	Technology string    `json:"technology" yaml:"technology"`
	LibraryID  string    `json:"library_id" yaml:"library_id"`
	Version    string    `json:"version,omitempty" yaml:"version,omitempty"`
	CachedAt   time.Time `json:"cached_at" yaml:"cached_at"`
	Hash       string    `json:"hash,omitempty" yaml:"hash,omitempty"`
}

// Validate reports whether the cached documentation entry is well formed.
func (d TechDoc) Validate() error {
	if strings.TrimSpace(d.LibraryID) == "" {
		return fmt.Errorf("tech doc: library id is required")
	}
	if strings.TrimSpace(d.Technology) == "" {
		return fmt.Errorf("tech doc: technology is required")
	}
	if strings.TrimSpace(d.Content) == "" {
		return fmt.Errorf("tech doc: content is required")
	}
	return nil
}

// ComputeHash sets Hash to the sha256 of LibraryID, Version and Content.
func (d *TechDoc) ComputeHash() {
	h := sha256.Sum256([]byte(d.LibraryID + "\x00" + d.Version + "\x00" + d.Content))
	d.Hash = fmt.Sprintf("%x", h)
}

// Ref returns the lightweight index row of the entry.
func (d TechDoc) Ref() TechDocRef {
	return TechDocRef{
		Technology: d.Technology,
		LibraryID:  d.LibraryID,
		Version:    d.Version,
		CachedAt:   d.CachedAt,
		Hash:       d.Hash,
	}
}
