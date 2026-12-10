package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/doccache"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// DocStoreSQLite persists cached documentation in the unified knowledge_items
// table (kind = 'doc') of the shared knowledge database.
type DocStoreSQLite struct {
	db *platsqlite.DB
}

var _ doccache.DocStore = (*DocStoreSQLite)(nil)

// NewDocStoreSQLite wires the store to an open SQLite database.
func NewDocStoreSQLite(db *platsqlite.DB) *DocStoreSQLite {
	return &DocStoreSQLite{db: db}
}

// GetDoc returns the cached documentation for libraryID, or nil when absent.
func (s *DocStoreSQLite) GetDoc(ctx context.Context, libraryID string) (*project.TechDoc, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT payload FROM knowledge_items WHERE id = ? AND kind = 'doc';", "doc:"+libraryID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	var doc project.TechDoc
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return nil, fmt.Errorf("doc store: unmarshal %q: %w", libraryID, err)
	}
	return &doc, nil
}

// PutDoc persists one cached documentation entry, computing its hash.
func (s *DocStoreSQLite) PutDoc(ctx context.Context, doc project.TechDoc) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := doc.Validate(); err != nil {
		return err
	}
	doc.ComputeHash()
	data, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("doc store: marshal: %w", err)
	}

	now := time.Now().UTC()
	itemID := "doc:" + doc.LibraryID
	title := doc.Technology + " (" + doc.LibraryID + ")"
	sourceURL := "https://" + strings.TrimPrefix(doc.LibraryID, "/")
	slug := normalizeTopicSlug(doc.Technology)

	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		topicID, err := ensureTopicTx(ctx, tx, slug, doc.Technology, "library")
		if err != nil {
			return fmt.Errorf("doc store: %w", err)
		}

		const query = `
INSERT INTO knowledge_items (id, topic_id, kind, title, source_url, payload, score, created_at, updated_at)
VALUES (?, ?, 'doc', ?, ?, ?, 0, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	topic_id = excluded.topic_id,
	title = excluded.title,
	source_url = excluded.source_url,
	payload = excluded.payload,
	updated_at = excluded.updated_at;
`
		if _, err := tx.ExecContext(ctx, query, itemID, topicID, title, sourceURL, string(data), now, now); err != nil {
			return fmt.Errorf("doc store: put %q: %w", doc.LibraryID, err)
		}
		return nil
	})
}

// ListDocs returns the lightweight index of every cached technology, sorted by technology.
func (s *DocStoreSQLite) ListDocs(ctx context.Context) ([]project.TechDocRef, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT payload FROM knowledge_items WHERE kind = 'doc';")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var refs []project.TechDocRef
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var doc project.TechDoc
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			continue
		}
		refs = append(refs, doc.Ref())
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].Technology < refs[j].Technology })
	return refs, nil
}
