package search_test

import (
	"context"
	"errors"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/search"
)

type candidateSource struct {
	docs  []search.Document
	err   error
	query string
	limit int
}

func (s *candidateSource) CollectSearchCandidates(_ context.Context, query string, limit int) ([]search.Document, error) {
	s.query, s.limit = query, limit
	return s.docs, s.err
}

type querySource struct {
	docs  []search.Document
	err   error
	query string
	limit int
	calls int
}

func (s *querySource) CollectSearchCandidates(_ context.Context, query string, limit int) ([]search.Document, error) {
	s.query, s.limit, s.calls = query, limit, s.calls+1
	return s.docs, s.err
}

func TestMemorySearchServiceUsesBoundedCandidatesAndSecondarySources(t *testing.T) {
	project := &candidateSource{docs: []search.Document{{
		ID: "decision-1", Source: "memory", Category: "decision", Title: "SQLite FTS5", Content: "bounded lexical search",
	}}}
	lineage := &querySource{docs: []search.Document{{
		ID: "lineage-1", Source: "lineage", Category: "run", Title: "SQLite search", Content: "FTS5 search was verified",
	}}}

	results, err := search.NewMemorySearchService().Search(context.Background(), "SQLite FTS5", search.Filter{Limit: 5}, project, lineage)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if project.query != "SQLite FTS5" || project.limit != search.DefaultCandidateLimit {
		t.Fatalf("candidate call = (%q, %d), want query and limit %d", project.query, project.limit, search.DefaultCandidateLimit)
	}
	if lineage.calls != 1 || lineage.query != project.query || lineage.limit != project.limit {
		t.Fatalf("secondary source call = (%d, %q, %d), want same query and limit", lineage.calls, lineage.query, lineage.limit)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want project memory and lineage", len(results))
	}
}

func TestMemorySearchServiceReturnsPartialResultsAndSourceError(t *testing.T) {
	project := &candidateSource{docs: []search.Document{{
		ID: "decision-1", Source: "memory", Category: "decision", Title: "SQLite FTS5", Content: "search",
	}}, err: errors.New("candidate source unavailable")}
	lineage := &querySource{docs: []search.Document{{
		ID: "lineage-1", Source: "lineage", Category: "run", Title: "SQLite search", Content: "FTS5 search",
	}}}

	results, err := search.NewMemorySearchService().Search(context.Background(), "SQLite FTS5", search.Filter{Limit: 5}, project, lineage)
	if err == nil {
		t.Fatal("Search error = nil, want candidate source error")
	}
	if len(results) != 1 || results[0].Document.ID != "lineage-1" {
		t.Fatalf("partial results = %+v, want lineage result", results)
	}
}

func TestLikeContainsPatternEscapesWildcards(t *testing.T) {
	if got, want := search.LikeContainsPattern(`a%b_c\d`), `%a\%b\_c\\d%`; got != want {
		t.Fatalf("LikeContainsPattern = %q, want %q", got, want)
	}
}
