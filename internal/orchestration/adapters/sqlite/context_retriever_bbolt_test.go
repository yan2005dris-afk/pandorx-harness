package sqlite_test

import (
	"context"
	"strings"
	"testing"
	"time"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/search"
)

type fakeCollector struct {
	docs  []search.Document
	err   error
	query string
	limit int
}

func (f *fakeCollector) CollectSearchCandidates(_ context.Context, query string, limit int) ([]search.Document, error) {
	f.query, f.limit = query, limit
	return f.docs, f.err
}

type fakeCandidateCollector struct {
	docs  []search.Document
	query string
	limit int
	calls int
}

func (f *fakeCandidateCollector) CollectSearchCandidates(_ context.Context, query string, limit int) ([]search.Document, error) {
	f.query, f.limit, f.calls = query, limit, f.calls+1
	return f.docs, nil
}

func TestTheRetrieverRanksBothSourcesDeterministically(t *testing.T) {
	memDocs := []search.Document{
		{
			ID:        "dec-1",
			Source:    "memory",
			Category:  "decision",
			Title:     "PostgreSQL Database",
			Content:   "Chose PostgreSQL for transactional ACID consistency.",
			CreatedAt: time.Now(),
		},
	}
	lineageDocs := []search.Document{
		{
			ID:        "lin-1",
			Source:    "lineage",
			Category:  "run",
			Title:     "Add PostgreSQL migrations",
			Content:   "Migrated PostgreSQL schema with ACID safeguards.",
			CreatedAt: time.Now(),
		},
	}

	col1 := &fakeCollector{docs: memDocs}
	col2 := &fakeCollector{docs: lineageDocs}

	retriever := orchsqlite.NewContextRetrieverBbolt(col1, col2)
	ctx := context.Background()

	res1, err := retriever.RetrieveContext(ctx, "PostgreSQL ACID")
	if err != nil {
		t.Fatalf("res1 err: %v", err)
	}
	res2, err := retriever.RetrieveContext(ctx, "PostgreSQL ACID")
	if err != nil {
		t.Fatalf("res2 err: %v", err)
	}

	if res1 == "" {
		t.Fatalf("expected non-empty retrieval result")
	}
	if res1 != res2 {
		t.Fatalf("expected deterministic output across calls")
	}

	if !strings.Contains(res1, "[memory/decision] PostgreSQL Database") {
		t.Errorf("expected memory decision in results, got:\n%s", res1)
	}
	if !strings.Contains(res1, "[lineage/run] Add PostgreSQL migrations") {
		t.Errorf("expected lineage run in results, got:\n%s", res1)
	}
}

func TestTheRetrieverUsesSharedMemorySearchCandidatePath(t *testing.T) {
	projectMemory := &fakeCandidateCollector{docs: []search.Document{{
		ID: "decision-1", Source: "memory", Category: "decision", Title: "SQLite FTS5",
		Content: "bounded memory lookup",
	}}}
	lineage := &fakeCollector{docs: []search.Document{{
		ID: "lineage-1", Source: "lineage", Category: "run", Title: "SQLite search run",
		Content: "verified FTS5 retrieval",
	}}}

	retriever := orchsqlite.NewContextRetrieverBbolt(projectMemory, lineage)
	got, err := retriever.RetrieveContext(context.Background(), "SQLite FTS5")
	if err != nil {
		t.Fatalf("RetrieveContext: %v", err)
	}
	if projectMemory.calls != 1 || projectMemory.query != "SQLite FTS5" || projectMemory.limit != search.DefaultCandidateLimit {
		t.Fatalf("candidate source call = (%d, %q, %d), want one query with limit %d", projectMemory.calls, projectMemory.query, projectMemory.limit, search.DefaultCandidateLimit)
	}
	if !strings.Contains(got, "[memory/decision] SQLite FTS5") || !strings.Contains(got, "[lineage/run] SQLite search run") {
		t.Fatalf("expected memory and lineage results from shared search service, got:\n%s", got)
	}
}

func TestTheRetrieverTruncatesOnALineBoundary(t *testing.T) {
	var docs []search.Document
	for i := 0; i < 50; i++ {
		docs = append(docs, search.Document{
			ID:        string(rune('a' + (i % 26))),
			Source:    "memory",
			Category:  "pattern",
			Title:     "Pattern title " + strings.Repeat("A", 150),
			Content:   "Searchable keyword repeated here " + strings.Repeat("B", 150),
			CreatedAt: time.Now(),
		})
	}

	col := &fakeCollector{docs: docs}
	retriever := orchsqlite.NewContextRetrieverBbolt(col)

	res, err := retriever.RetrieveContext(context.Background(), "Searchable keyword")
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	if len(res) > 4000 {
		t.Errorf("expected max 4000 bytes, got %d", len(res))
	}

	lines := strings.Split(res, "\n")
	for _, line := range lines {
		if !strings.HasPrefix(line, "- [") {
			t.Errorf("line truncated midway: %q", line)
		}
	}
}
