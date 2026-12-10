package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/search"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// LineageSearchSource extracts searchable documents from recorded execution lineages in SQLite.
type LineageSearchSource struct {
	db *platsqlite.DB
}

// NewLineageSearchSource wires LineageSearchSource to an open SQLite database.
func NewLineageSearchSource(db *platsqlite.DB) *LineageSearchSource {
	return &LineageSearchSource{db: db}
}

// CollectDocuments retrieves lineage runs and their steps as search.Document.
func (s *LineageSearchSource) CollectDocuments(ctx context.Context) ([]search.Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, "SELECT payload FROM lineages;")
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
		var l orchestration.Lineage
		if err := json.Unmarshal([]byte(raw), &l); err != nil {
			continue
		}

		docs = append(docs, lineageDocuments(&l)...)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return docs, nil
}

// CollectSearchCandidates returns query-matched lineage runs and steps from a
// bounded SQL result. The schema has no FTS index, so SQLite applies escaped
// LIKE predicates and the adapter caps both rows and emitted documents.
func (s *LineageSearchSource) CollectSearchCandidates(ctx context.Context, query string, limit int) ([]search.Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	terms := search.QueryTerms(query)
	if len(terms) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = search.DefaultCandidateLimit
	}
	clauses := make([]string, 0, len(terms))
	args := make([]any, 0, len(terms)*3+1)
	for _, term := range terms {
		clauses = append(clauses, `(lower(flow_name) LIKE ? ESCAPE '\' OR lower(task) LIKE ? ESCAPE '\' OR lower(payload) LIKE ? ESCAPE '\')`)
		pattern := search.LikeContainsPattern(term)
		args = append(args, pattern, pattern, pattern)
	}
	args = append(args, limit)
	querySQL := `SELECT payload FROM lineages WHERE ` + strings.Join(clauses, " OR ") + ` ORDER BY created_at DESC, id ASC LIMIT ?;`
	rows, err := s.db.QueryContext(ctx, querySQL, args...)
	if err != nil {
		return nil, fmt.Errorf("lineage search source: query candidates: %w", err)
	}
	defer rows.Close()

	var docs []search.Document
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var lineage orchestration.Lineage
		if err := json.Unmarshal([]byte(raw), &lineage); err != nil {
			continue
		}
		for _, doc := range lineageDocuments(&lineage) {
			if !documentMatchesTerms(doc, terms) {
				continue
			}
			docs = append(docs, doc)
			if len(docs) == limit {
				break
			}
		}
		if len(docs) == limit {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return docs, nil
}

func lineageDocuments(l *orchestration.Lineage) []search.Document {
	if l == nil {
		return nil
	}
	docs := []search.Document{{
		ID: l.ID, Source: "lineage", Category: "run",
		Title:     fmt.Sprintf("Flow %s: %s", l.FlowName, l.Task),
		Content:   fmt.Sprintf("Task: %s\nState: %s\nStatus: %s", l.Task, l.State, l.Status),
		CreatedAt: l.StartedAt,
	}}
	for _, step := range l.StepsList() {
		if step == nil {
			continue
		}
		docs = append(docs, search.Document{
			ID: fmt.Sprintf("%s/%s", l.ID, step.StepID), Source: "lineage", Category: "step",
			Title:   fmt.Sprintf("[%s] %s (%s - %s)", l.FlowName, step.StepID, step.Kind, step.Provider),
			Content: step.Output, CreatedAt: step.StartedAt,
		})
	}
	return docs
}

func documentMatchesTerms(doc search.Document, terms []string) bool {
	text := strings.ToLower(doc.Title + " " + doc.Content)
	for _, term := range terms {
		if strings.Contains(text, term) {
			return true
		}
	}
	return false
}
