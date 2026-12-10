package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/knowledge"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/search"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// KnowledgeStoreSQLite implements knowledge.KnowledgeStore over SQLite.
// It writes community findings to the global knowledge database and
// project decisions to the workspace project database.
type KnowledgeStoreSQLite struct {
	knowledgeDB *platsqlite.DB
	projectDB   *platsqlite.DB
}

var _ knowledge.KnowledgeStore = (*KnowledgeStoreSQLite)(nil)

// NewKnowledgeStoreSQLite creates a new KnowledgeStoreSQLite.
func NewKnowledgeStoreSQLite(knowledgeDB *platsqlite.DB, projectDB *platsqlite.DB) *KnowledgeStoreSQLite {
	return &KnowledgeStoreSQLite{
		knowledgeDB: knowledgeDB,
		projectDB:   projectDB,
	}
}

// PutFinding stores a community finding in the global knowledge DB.
// It returns updated=true if an existing record under the same normalized query was replaced.
func (s *KnowledgeStoreSQLite) PutFinding(ctx context.Context, finding project.CommunityFinding) (bool, error) {
	if s.knowledgeDB == nil {
		return false, fmt.Errorf("knowledge store sqlite: knowledge database is not open")
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := finding.Validate(); err != nil {
		return false, fmt.Errorf("knowledge store sqlite: %w", err)
	}
	if finding.CachedAt.IsZero() {
		finding.CachedAt = time.Now().UTC()
	}
	key := project.NormalizeKnowledgeQuery(finding.Query)
	data, err := json.Marshal(finding)
	if err != nil {
		return false, fmt.Errorf("knowledge store sqlite: marshal finding: %w", err)
	}

	var updated bool
	err = s.knowledgeDB.WithTx(ctx, func(tx *sql.Tx) error {
		var existingRaw string
		err := tx.QueryRowContext(ctx, "SELECT payload FROM knowledge_items WHERE id = ? AND kind = 'gotcha';", "gotcha:"+key).Scan(&existingRaw)
		if err == nil {
			updated = true
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		if err := upsertGotchaItemTx(ctx, tx, key, finding, string(data)); err != nil {
			return fmt.Errorf("knowledge store sqlite: %w", err)
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return updated, nil
}

func upsertGotchaItemTx(ctx context.Context, tx *sql.Tx, key string, finding project.CommunityFinding, payload string) error {
	topicID, err := ensureTopicTx(ctx, tx, "community", "Community", "community")
	if err != nil {
		return err
	}
	title := strings.TrimSpace(finding.Title)
	if title == "" {
		title = finding.Query
	}
	now := time.Now().UTC()
	const upsert = `
INSERT INTO knowledge_items (id, topic_id, kind, title, source_url, payload, score, created_at, updated_at)
VALUES (?, ?, 'gotcha', ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	topic_id = excluded.topic_id,
	title = excluded.title,
	source_url = excluded.source_url,
	payload = excluded.payload,
	score = excluded.score,
	updated_at = excluded.updated_at;
`
	if _, err := tx.ExecContext(ctx, upsert, "gotcha:"+key, topicID, title, finding.SourceURL, payload, finding.Score, now, now); err != nil {
		return fmt.Errorf("put finding %q: %w", key, err)
	}
	return nil
}

func ensureTopicTx(ctx context.Context, tx *sql.Tx, slug, name, category string) (string, error) {
	if slug == "" {
		slug = "general"
	}
	if strings.TrimSpace(name) == "" {
		name = slug
	}
	const insertTopic = `
INSERT OR IGNORE INTO knowledge_topics (id, name, slug, category, description, created_at)
VALUES (?, ?, ?, ?, '', ?);`
	if _, err := tx.ExecContext(ctx, insertTopic, "topic-"+slug, name, slug, category, time.Now().UTC()); err != nil {
		return "", fmt.Errorf("ensure topic %q: %w", slug, err)
	}
	var id string
	if err := tx.QueryRowContext(ctx, "SELECT id FROM knowledge_topics WHERE slug = ? LIMIT 1;", slug).Scan(&id); err != nil {
		return "", fmt.Errorf("lookup topic %q: %w", slug, err)
	}
	return id, nil
}

func normalizeTopicSlug(raw string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "general"
	}
	return slug
}

// PutDecision stores a decision in the project workspace database.
// It returns updated=true if an existing decision under the same ID was replaced.
func (s *KnowledgeStoreSQLite) PutDecision(ctx context.Context, decision project.Decision) (bool, error) {
	if s.projectDB == nil {
		return false, fmt.Errorf("knowledge store sqlite: project database is not open")
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := decision.Validate(); err != nil {
		return false, fmt.Errorf("knowledge store sqlite: %w", err)
	}

	payload, err := json.Marshal(decision)
	if err != nil {
		return false, fmt.Errorf("knowledge store sqlite: marshal decision %q: %w", decision.ID, err)
	}

	var updated bool
	err = s.projectDB.WithTx(ctx, func(tx *sql.Tx) error {
		var existing string
		err := tx.QueryRowContext(ctx, "SELECT id FROM project_decisions WHERE id = ?;", decision.ID).Scan(&existing)
		if err == nil {
			updated = true
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		query := `
INSERT INTO project_decisions (id, category, stage, title, payload, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	category = excluded.category,
	stage = excluded.stage,
	title = excluded.title,
	payload = excluded.payload,
	updated_at = excluded.updated_at;
`
		stage := string(decision.Stage)
		_, err = tx.ExecContext(ctx, query, decision.ID, string(decision.Category), stage, decision.Title, string(payload), time.Now().UTC())
		return err
	})
	if err != nil {
		return false, fmt.Errorf("knowledge store sqlite: put decision %q: %w", decision.ID, err)
	}
	return updated, nil
}

// SearchFree performs free text search across stored gotchas and tech docs in knowledge_items
// using SQLite FTS5 MATCH + bm25() to pre-filter candidates without scanning the full table.
func (s *KnowledgeStoreSQLite) SearchFree(ctx context.Context, query string, limit int) ([]knowledge.SearchResult, error) {
	if s.knowledgeDB == nil {
		return nil, fmt.Errorf("knowledge store sqlite: knowledge database is not open")
	}
	if limit <= 0 {
		limit = 5
	}

	ftsQuery := fts5MatchQuery(query)
	if ftsQuery == "" {
		return nil, nil
	}
	candidateLimit := limit * 10
	if candidateLimit < 50 {
		candidateLimit = 50
	}
	// FTS5 can produce candidates in rank order directly. Pin the rank
	// function to BM25 so the candidate scores match the search contract.
	const ftsSQL = `
SELECT k.id, k.kind, k.source_url, k.payload, k.updated_at
FROM knowledge_items k
JOIN knowledge_items_fts f ON f.id = k.id
WHERE k.kind IN ('gotcha', 'doc', 'practice') AND knowledge_items_fts MATCH ?
  AND f.rank MATCH 'bm25()'
ORDER BY f.rank
LIMIT ?;`
	rows, err := s.knowledgeDB.QueryContext(ctx, ftsSQL, ftsQuery, candidateLimit)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("knowledge store sqlite: query knowledge_items: %w", err)
	}

	docs, sourceURLByID, err := collectKnowledgeDocs(rows)
	if err != nil {
		return nil, err
	}

	relRepo := NewRelationRepositorySQLite(nil, s.knowledgeDB)
	enrichKnowledgeRelations(ctx, relRepo, docs)

	engine := search.NewEngine()
	results := engine.Search(ctx, docs, query, search.Filter{Limit: limit})

	out := make([]knowledge.SearchResult, 0, len(results))
	for _, r := range results {
		srcURL := sourceURLByID[r.Document.ID]
		if srcURL == "" && strings.HasPrefix(r.Document.ID, "doc:") {
			libID := strings.TrimPrefix(r.Document.ID, "doc:")
			srcURL = "https://" + strings.TrimPrefix(libID, "/")
		}

		out = append(out, knowledge.SearchResult{
			ID:             r.Document.ID,
			Title:          r.Document.Title,
			Content:        r.Document.Content,
			SourceURL:      srcURL,
			Source:         r.Document.Source,
			Score:          r.Score,
			SupersededBy:   r.SupersededBy,
			RelatedRecords: r.RelatedRecords,
		})
	}

	return out, nil
}

func collectKnowledgeDocs(rows *sql.Rows) ([]search.Document, map[string]string, error) {
	sourceURLByID := make(map[string]string)
	if rows == nil {
		return nil, sourceURLByID, nil
	}
	defer rows.Close()

	var docs []search.Document
	for rows.Next() {
		var id, kind, srcURL, raw string
		var updatedAt time.Time
		if err := rows.Scan(&id, &kind, &srcURL, &raw, &updatedAt); err != nil {
			return nil, nil, err
		}
		switch kind {
		case "gotcha":
			var f project.CommunityFinding
			if err := json.Unmarshal([]byte(raw), &f); err == nil {
				title := f.Title
				if title == "" {
					title = f.Query
				}
				content := f.Solution
				if f.Problem != "" && f.Problem != f.Query {
					content = f.Problem + "\n\n" + f.Solution
				}
				if f.SourceURL != "" {
					srcURL = f.SourceURL
				}
				sourceURLByID[id] = srcURL
				docs = append(docs, search.Document{
					ID:        id,
					Source:    "gotcha",
					Category:  "gotcha",
					Title:     title,
					Content:   content,
					CreatedAt: updatedAt,
				})
			}
		case "doc":
			var td project.TechDoc
			if err := json.Unmarshal([]byte(raw), &td); err == nil {
				if srcURL == "" {
					srcURL = "https://" + strings.TrimPrefix(td.LibraryID, "/")
				}
				sourceURLByID[id] = srcURL
				docs = append(docs, search.Document{
					ID:        id,
					Source:    "doc",
					Category:  "doc",
					Title:     td.Technology + " (" + td.LibraryID + ")",
					Content:   td.Content,
					CreatedAt: updatedAt,
				})
			}
		case "practice":
			var p project.PracticeItem
			if err := json.Unmarshal([]byte(raw), &p); err == nil {
				if srcURL == "" && p.SourceURL != "" {
					srcURL = p.SourceURL
				}
				sourceURLByID[id] = srcURL
				docs = append(docs, search.Document{
					ID:        id,
					Source:    "practice",
					Category:  "practice",
					Title:     p.Title,
					Content:   p.Content,
					CreatedAt: updatedAt,
				})
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	return docs, sourceURLByID, nil
}

// fts5MatchQuery sanitizes free-text input into safe double-quoted OR tokens
// for SQLite FTS5 MATCH queries, preventing syntax errors from operators like
// ':', '*', '+', '-', or parentheses.
func fts5MatchQuery(query string) string {
	var tokens []string
	var cur strings.Builder
	for _, r := range strings.ToLower(query) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else if cur.Len() > 0 {
			tok := cur.String()
			if len(tok) > 1 {
				tokens = append(tokens, `"`+tok+`"`)
			}
			cur.Reset()
		}
	}
	if cur.Len() > 1 {
		tokens = append(tokens, `"`+cur.String()+`"`)
	}
	return strings.Join(tokens, " OR ")
}

// ReindexKnowledge is no longer needed since vector embeddings have been
// removed in favor of pure FTS5 BM25 search. It returns a result indicating
// that reindexing is no longer necessary.
func (s *KnowledgeStoreSQLite) ReindexKnowledge(ctx context.Context) (project.ReindexResult, error) {
	return project.ReindexResult{}, nil
}

// SyncPractice stores or skips a practice guideline. Returns (stored, updated, error).
// Idempotent: if the same ID exists with the same Hash, it is a no-op.
func (s *KnowledgeStoreSQLite) SyncPractice(ctx context.Context, p project.PracticeItem) (stored bool, updated bool, err error) {
	if s.knowledgeDB == nil {
		return false, false, fmt.Errorf("knowledge store sqlite: knowledge database is not open")
	}
	if err := ctx.Err(); err != nil {
		return false, false, err
	}
	if p.ID == "" {
		return false, false, fmt.Errorf("knowledge store sqlite: practice ID is required")
	}
	if p.Content == "" {
		return false, false, fmt.Errorf("knowledge store sqlite: practice content is required")
	}

	data, err := json.Marshal(p)
	if err != nil {
		return false, false, fmt.Errorf("knowledge store sqlite: marshal practice: %w", err)
	}

	err = s.knowledgeDB.WithTx(ctx, func(tx *sql.Tx) error {
		var existingHash string
		err := tx.QueryRowContext(ctx, "SELECT payload FROM knowledge_items WHERE id = ? AND kind = 'practice';", p.ID).Scan(&existingHash)
		if err == nil {
			// Record exists — check hash
			var existing project.PracticeItem
			if unmarshalErr := json.Unmarshal(data, &existing); unmarshalErr != nil {
				// Fallback: re-query to get the existing payload
				var existingRaw string
				if queryErr := tx.QueryRowContext(ctx, "SELECT payload FROM knowledge_items WHERE id = ? AND kind = 'practice';", p.ID).Scan(&existingRaw); queryErr == nil {
					if unmarshalErr2 := json.Unmarshal([]byte(existingRaw), &existing); unmarshalErr2 == nil {
						if existing.Hash == p.Hash {
							// Same content, no-op
							return nil
						}
					}
				}
			}
			updated = true
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		return upsertPracticeItemTx(ctx, tx, p, string(data))
	})
	if err != nil {
		return false, false, err
	}
	if !updated {
		stored = true
	}
	return stored, updated, nil
}

func upsertPracticeItemTx(ctx context.Context, tx *sql.Tx, p project.PracticeItem, payload string) error {
	topicID, err := ensureTopicTx(ctx, tx, "practices", "Practices", "practices")
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	const upsert = `
INSERT INTO knowledge_items (id, topic_id, kind, title, source_url, payload, score, created_at, updated_at)
VALUES (?, ?, 'practice', ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	topic_id = excluded.topic_id,
	title = excluded.title,
	source_url = excluded.source_url,
	payload = excluded.payload,
	score = excluded.score,
	updated_at = excluded.updated_at;
`
	if _, err := tx.ExecContext(ctx, upsert, p.ID, topicID, p.Title, p.SourceURL, payload, 100, now, now); err != nil {
		return fmt.Errorf("sync practice %q: %w", p.ID, err)
	}
	return nil
}
