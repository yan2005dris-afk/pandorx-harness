package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/relations"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/search"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// SearchSource provides searchable documents from project memory stored in SQLite.
type SearchSource struct {
	db *platsqlite.DB
}

// NewSearchSource wires SearchSource to an open SQLite database.
func NewSearchSource(db *platsqlite.DB) *SearchSource {
	return &SearchSource{db: db}
}

// CollectDocuments retrieves all decisions and work log entries as search.Document.
func (s *SearchSource) CollectDocuments(ctx context.Context) ([]search.Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var docs []search.Document
	relRepo := NewRelationRepositorySQLite(s.db, nil)

	// 1. Collect decisions
	decRows, err := s.db.QueryContext(ctx, "SELECT payload FROM project_decisions;")
	if err != nil {
		return nil, err
	}
	defer decRows.Close()

	for decRows.Next() {
		doc, ok, err := scanDecisionPayloadRow(decRows)
		if err != nil {
			return nil, err
		}
		if ok {
			docs = append(docs, doc)
		}
	}
	if err := decRows.Err(); err != nil {
		return nil, err
	}
	_ = decRows.Close()

	for i := range docs {
		enrichDocumentRelations(ctx, relRepo, &docs[i], relations.Reference{
			Scope: relations.ScopeProject,
			Kind:  relations.KindDecision,
			ID:    docs[i].ID,
		})
	}

	// 2. Collect work log entries
	wlRows, err := s.db.QueryContext(ctx, "SELECT payload FROM project_work_log;")
	if err != nil {
		return nil, err
	}
	defer wlRows.Close()

	wlStart := len(docs)
	for wlRows.Next() {
		var raw string
		if err := wlRows.Scan(&raw); err != nil {
			return nil, err
		}
		var e project.WorkLogEntry
		if err := json.Unmarshal([]byte(raw), &e); err != nil {
			continue
		}
		body := e.Body
		if body == "" && len(e.Files) > 0 {
			body = fmt.Sprintf("Files: %v", e.Files)
		}
		docs = append(docs, search.Document{
			ID:        e.ID,
			Source:    "memory",
			Category:  "worklog",
			Title:     fmt.Sprintf("%s: %s", e.Kind, e.Title),
			Content:   body,
			CreatedAt: time.Now(),
		})
	}
	if err := wlRows.Err(); err != nil {
		return nil, err
	}
	_ = wlRows.Close()

	for i := wlStart; i < len(docs); i++ {
		enrichDocumentRelations(ctx, relRepo, &docs[i], relations.Reference{
			Scope: relations.ScopeProject,
			Kind:  relations.KindWorkLog,
			ID:    docs[i].ID,
		})
	}

	return docs, nil
}

// CollectMatchingDecisions pre-filters project decisions using SQLite FTS5
// MATCH + bm25() without loading unrelated rows into memory.
func (s *SearchSource) CollectMatchingDecisions(ctx context.Context, query string, limit int) ([]search.Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ftsQuery := fts5MatchQuery(query)
	if ftsQuery == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}

	const q = `
SELECT d.payload, d.importance, d.access_count, d.last_accessed_at,
       bm25(project_decisions_fts, 10.0, 1.0)
FROM project_decisions d
JOIN project_decisions_fts f ON f.id = d.id
WHERE project_decisions_fts MATCH ?
  AND COALESCE(json_extract(d.payload, '$.state'), 'approved') NOT IN ('rejected', 'superseded')
ORDER BY bm25(project_decisions_fts, 10.0, 1.0)
LIMIT ?;`
	rows, err := s.db.QueryContext(ctx, q, ftsQuery, limit)
	if err != nil {
		return nil, fmt.Errorf("search source sqlite: fts5 query: %w", err)
	}
	defer rows.Close()

	var docs []search.Document
	for rows.Next() {
		doc, ok, err := scanRankedDecisionRow(rows)
		if err != nil {
			return nil, err
		}
		if ok {
			docs = append(docs, doc)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	_ = rows.Close()

	relRepo := NewRelationRepositorySQLite(s.db, nil)
	for i := range docs {
		enrichDocumentRelations(ctx, relRepo, &docs[i], relations.Reference{
			Scope: relations.ScopeProject,
			Kind:  relations.KindDecision,
			ID:    docs[i].ID,
		})
	}
	return docs, nil
}

// CollectSearchCandidates returns FTS-prefiltered decisions plus work log
// documents for the shared memory search service. Project decisions are never
// loaded wholesale for a query; work logs remain available as before.
func (s *SearchSource) CollectSearchCandidates(ctx context.Context, query string, limit int) ([]search.Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if fts5MatchQuery(query) == "" {
		return nil, nil
	}
	decisions, err := s.CollectMatchingDecisions(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	worklogs, err := s.collectWorkLogCandidates(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	return append(decisions, worklogs...), nil
}

func (s *SearchSource) collectWorkLogCandidates(ctx context.Context, query string, limit int) ([]search.Document, error) {
	terms := search.QueryTerms(query)
	if len(terms) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = search.DefaultCandidateLimit
	}
	clauses := make([]string, 0, len(terms))
	args := make([]any, 0, len(terms)+1)
	for _, term := range terms {
		clauses = append(clauses, `lower(payload) LIKE ? ESCAPE '\'`)
		args = append(args, search.LikeContainsPattern(term))
	}
	args = append(args, limit)
	querySQL := `SELECT payload FROM project_work_log WHERE ` + strings.Join(clauses, " OR ") + ` ORDER BY seq DESC, id ASC LIMIT ?;`
	rows, err := s.db.QueryContext(ctx, querySQL, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var docs []search.Document
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var entry project.WorkLogEntry
		if err := json.Unmarshal([]byte(raw), &entry); err != nil {
			continue
		}
		body := entry.Body
		if body == "" && len(entry.Files) > 0 {
			body = fmt.Sprintf("Files: %v", entry.Files)
		}
		docs = append(docs, search.Document{
			ID: entry.ID, Source: "memory", Category: "worklog",
			Title: fmt.Sprintf("%s: %s", entry.Kind, entry.Title), Content: body, CreatedAt: entry.CreatedAt,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	relRepo := NewRelationRepositorySQLite(s.db, nil)
	for i := range docs {
		enrichDocumentRelations(ctx, relRepo, &docs[i], relations.Reference{
			Scope: relations.ScopeProject,
			Kind:  relations.KindWorkLog,
			ID:    docs[i].ID,
		})
	}
	return docs, nil
}

// enrichDocumentRelations loads 1-hop project_relations for ref while strictly
// staying within the workspace database (never touching global knowledge DB).
func enrichDocumentRelations(ctx context.Context, relRepo *RelationRepositorySQLite, doc *search.Document, ref relations.Reference) {
	if relRepo == nil || doc == nil {
		return
	}
	if err := ref.Validate(); err != nil {
		return
	}
	edges, err := relRepo.FindRelations(ctx, ref, relations.DirectionBoth, relations.MaxRelatedRecords)
	if err != nil || len(edges) == 0 {
		return
	}

	attachDocumentRelations(ctx, relRepo, doc, ref, edges)
}

func attachDocumentRelations(ctx context.Context, relRepo *RelationRepositorySQLite, doc *search.Document, ref relations.Reference, edges []relations.Relation) {
	if len(edges) == 0 {
		return
	}

	const maxLinks = 5
	linked := make([]relations.LinkedRecord, 0, min(len(edges), maxLinks))
	for _, edge := range edges {
		if edge.Type == relations.RelationSupersedes && edge.Target == ref && doc.SupersededBy == "" {
			doc.SupersededBy = edge.Source.ID
		}
		if len(linked) >= maxLinks {
			continue
		}
		other := edge.Source
		if edge.Source == ref {
			other = edge.Target
		}
		var summary relations.RecordSummary
		switch other.Scope {
		case relations.ScopeExternal:
			summary = relations.RecordSummary{Reference: other, Title: other.ID, Status: "unresolved"}
		case relations.ScopeKnowledge:
			if relRepo.knowledgeDB == nil {
				// Preserve strict scope isolation: SearchSource only owns projectDB.
				summary = relations.RecordSummary{Reference: other, Title: other.ID, Status: "knowledge"}
			} else if resolved, found, rerr := relRepo.Resolve(ctx, other); rerr != nil || !found {
				summary = relations.RecordSummary{Reference: other, Title: other.ID, Status: "missing"}
			} else {
				summary = resolved
			}
		default:
			resolved, found, rerr := relRepo.Resolve(ctx, other)
			if rerr != nil || !found {
				summary = relations.RecordSummary{Reference: other, Title: other.ID, Status: "missing"}
			} else {
				summary = resolved
			}
		}
		linked = append(linked, relations.LinkedRecord{Relation: edge, Record: summary})
	}
	doc.RelatedRecords = linked
}

func enrichKnowledgeRelations(ctx context.Context, relRepo *RelationRepositorySQLite, docs []search.Document) {
	refs := make([]relations.Reference, len(docs))
	for i := range docs {
		refs[i] = relations.Reference{Scope: relations.ScopeKnowledge, Kind: relations.KindKnowledgeItem, ID: docs[i].ID}
	}
	batch, err := relRepo.findKnowledgeRelations(ctx, refs)
	for i, ref := range refs {
		if err != nil {
			enrichDocumentRelations(ctx, relRepo, &docs[i], ref)
			continue
		}
		attachDocumentRelations(ctx, relRepo, &docs[i], ref, batch[ref])
	}
}

func scanDecisionPayloadRow(rows interface{ Scan(dest ...any) error }) (search.Document, bool, error) {
	var raw string
	if err := rows.Scan(&raw); err != nil {
		return search.Document{}, false, err
	}
	var d project.Decision
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return search.Document{}, false, nil
	}
	category := string(d.Category)
	if category == "" {
		category = "decision"
	}
	createdAt := time.Now()
	if !d.CreatedAt.IsZero() {
		createdAt = d.CreatedAt
	}
	return search.Document{
		ID:        d.ID,
		Source:    "memory",
		Category:  category,
		Title:     d.Title,
		Content:   d.Content,
		CreatedAt: createdAt,
	}, true, nil
}

func scanRankedDecisionRow(rows interface{ Scan(dest ...any) error }) (search.Document, bool, error) {
	var raw string
	var importance float64
	var accessCount int
	var lastAccessed sql.NullTime
	var bm25 float64
	if err := rows.Scan(&raw, &importance, &accessCount, &lastAccessed, &bm25); err != nil {
		return search.Document{}, false, err
	}
	doc, ok, err := scanDecisionPayload(raw)
	if err != nil || !ok {
		return doc, ok, err
	}
	doc.Importance = &importance
	doc.AccessCount = accessCount
	if lastAccessed.Valid {
		accessed := lastAccessed.Time
		doc.LastAccessedAt = &accessed
	}
	doc.FTSBM25 = &bm25
	return doc, true, nil
}

// RecordAccess records a set of recalled decision IDs in one transaction.
// Duplicate IDs count once per flow; callers can reuse this after each search flow.
func (s *SearchSource) RecordAccess(ctx context.Context, ids []string) error {
	if s.db == nil {
		return fmt.Errorf("search source sqlite: database is not open")
	}
	unique := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id != "" {
			unique[id] = struct{}{}
		}
	}
	if len(unique) == 0 {
		return nil
	}
	accessedAt := time.Now().UTC()
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		for id := range unique {
			_, err := tx.ExecContext(ctx, `UPDATE project_decisions
SET access_count = access_count + 1,
    last_accessed_at = ?,
    payload = json_set(payload, '$.access_count', access_count + 1, '$.last_accessed_at', ?)
WHERE id = ?`, accessedAt, accessedAt.Format(time.RFC3339Nano), id)
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func scanDecisionPayload(raw string) (search.Document, bool, error) {
	var d project.Decision
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return search.Document{}, false, nil
	}
	category := string(d.Category)
	if category == "" {
		category = "decision"
	}
	createdAt := time.Now()
	if !d.CreatedAt.IsZero() {
		createdAt = d.CreatedAt
	}
	return search.Document{ID: d.ID, Source: "memory", Category: category, Title: d.Title, Content: d.Content, CreatedAt: createdAt, State: string(d.State), NeedsReview: d.NeedsReview}, true, nil
}
