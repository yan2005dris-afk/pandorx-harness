package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/memory"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

// LineageSearchSource extracts searchable documents from recorded execution lineages in SQLite.
type LineageSearchSource struct {
	db *sqlite.DB
}

// NewLineageSearchSource wires LineageSearchSource to an open SQLite database.
func NewLineageSearchSource(db *sqlite.DB) *LineageSearchSource {
	return &LineageSearchSource{db: db}
}

// CollectDocuments retrieves lineage runs and their steps as search.Document.
func (s *LineageSearchSource) CollectDocuments(ctx context.Context) ([]memory.Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, "SELECT payload FROM lineages;")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var docs []memory.Document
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
func (s *LineageSearchSource) CollectSearchCandidates(ctx context.Context, query string, limit int) ([]memory.Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	terms := memory.QueryTerms(query)
	if len(terms) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = memory.DefaultCandidateLimit
	}
	clauses := make([]string, 0, len(terms))
	args := make([]any, 0, len(terms)*3+1)
	for _, term := range terms {
		clauses = append(clauses, `(lower(flow_name) LIKE ? ESCAPE '\' OR lower(task) LIKE ? ESCAPE '\' OR lower(payload) LIKE ? ESCAPE '\')`)
		pattern := memory.LikeContainsPattern(term)
		args = append(args, pattern, pattern, pattern)
	}
	args = append(args, limit)
	querySQL := `SELECT payload FROM lineages WHERE ` + strings.Join(clauses, " OR ") + ` ORDER BY created_at DESC, id ASC LIMIT ?;`
	rows, err := s.db.QueryContext(ctx, querySQL, args...)
	if err != nil {
		return nil, fmt.Errorf("lineage search source: query candidates: %w", err)
	}
	defer rows.Close()

	var docs []memory.Document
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

func lineageDocuments(l *orchestration.Lineage) []memory.Document {
	if l == nil {
		return nil
	}
	docs := []memory.Document{{
		ID: l.ID, Source: "lineage", Category: "run",
		Title:     fmt.Sprintf("Flow %s: %s", l.FlowName, l.Task),
		Content:   fmt.Sprintf("Task: %s\nState: %s\nStatus: %s", l.Task, l.State, l.Status),
		CreatedAt: l.StartedAt,
	}}
	for _, step := range l.StepsList() {
		if step == nil {
			continue
		}
		docs = append(docs, memory.Document{
			ID: fmt.Sprintf("%s/%s", l.ID, step.StepID), Source: "lineage", Category: "step",
			Title:   fmt.Sprintf("[%s] %s (%s - %s)", l.FlowName, step.StepID, step.Kind, step.Provider),
			Content: step.Output, CreatedAt: step.StartedAt,
		})
	}
	return docs
}

func documentMatchesTerms(doc memory.Document, terms []string) bool {
	text := strings.ToLower(doc.Title + " " + doc.Content)
	for _, term := range terms {
		if strings.Contains(text, term) {
			return true
		}
	}
	return false
}
