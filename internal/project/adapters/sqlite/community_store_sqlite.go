package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/doccache"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// CommunityStoreSQLite persists synthesized community findings in the unified
// knowledge_items table (kind = 'gotcha') of the shared knowledge database.
type CommunityStoreSQLite struct {
	db *platsqlite.DB
}

var _ doccache.CommunityStore = (*CommunityStoreSQLite)(nil)

// NewCommunityStoreSQLite wires the store to an open SQLite database.
func NewCommunityStoreSQLite(db *platsqlite.DB) *CommunityStoreSQLite {
	return &CommunityStoreSQLite{db: db}
}

// GetFinding returns the cached finding for query, or nil when absent.
func (s *CommunityStoreSQLite) GetFinding(ctx context.Context, query string) (*project.CommunityFinding, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	key := project.NormalizeKnowledgeQuery(query)
	if key == "" {
		return nil, nil
	}

	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT payload FROM knowledge_items WHERE id = ? AND kind = 'gotcha';", "gotcha:"+key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	var f project.CommunityFinding
	if err := json.Unmarshal([]byte(raw), &f); err != nil {
		return nil, fmt.Errorf("community store: unmarshal %q: %w", key, err)
	}
	return &f, nil
}

// PutFinding persists one finding under its normalized query, keeping the higher-scored finding.
func (s *CommunityStoreSQLite) PutFinding(ctx context.Context, finding project.CommunityFinding) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := finding.Validate(); err != nil {
		return err
	}
	if finding.CachedAt.IsZero() {
		finding.CachedAt = time.Now().UTC()
	}
	key := project.NormalizeKnowledgeQuery(finding.Query)
	data, err := json.Marshal(finding)
	if err != nil {
		return fmt.Errorf("community store: marshal: %w", err)
	}

	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var raw string
		err := tx.QueryRowContext(ctx, "SELECT payload FROM knowledge_items WHERE id = ? AND kind = 'gotcha';", "gotcha:"+key).Scan(&raw)
		if err == nil {
			var current project.CommunityFinding
			if json.Unmarshal([]byte(raw), &current) == nil && current.Score > finding.Score {
				return nil
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		if err := upsertGotchaItemTx(ctx, tx, key, finding, string(data)); err != nil {
			return fmt.Errorf("community store: %w", err)
		}
		return nil
	})
}
