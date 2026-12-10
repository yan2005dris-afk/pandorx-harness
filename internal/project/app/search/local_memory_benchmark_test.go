package search_test

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/recall"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/search"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// TestLocalProjectMemoryRetrievalBenchmark is an opt-in, read-only benchmark.
// It uses real project memories without printing or persisting their contents.
// Set PANDORX_BENCHMARK_DB to an existing project database to run it.
func TestLocalProjectMemoryRetrievalBenchmark(t *testing.T) {
	path := strings.TrimSpace(os.Getenv("PANDORX_BENCHMARK_DB"))
	if path == "" {
		t.Skip("set PANDORX_BENCHMARK_DB to run the local, read-only retrieval benchmark")
	}

	db, err := platsqlite.OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	decisions, err := projectsqlite.NewProjectRepositorySQLite(db).ListDecisions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	decisions = eligibleBenchmarkDecisions(decisions)
	queries := memoryPhraseQueries(decisions)
	if len(queries) < 30 {
		t.Fatalf("local project memory yields only %d benchmark queries; need at least 30", len(queries))
	}

	all := make([]search.Document, 0, len(decisions))
	byID := make(map[string]search.Document, len(decisions))
	for _, decision := range decisions {
		doc := benchmarkDocument(decision)
		all = append(all, doc)
		byID[doc.ID] = doc
	}
	source := &localFTSSource{db: db.DB, documents: byID}
	engine := search.NewEngine()
	searchService := search.NewMemorySearchService()
	recallService := recall.NewService(searchService, source, nil)
	metrics := map[string]*benchmarkMetrics{
		"baseline_bm25": {}, "fts5_bm25": {}, "d3_ranking": {}, "recall_mmr": {},
	}

	for _, item := range queries {
		measure := func(name string, fn func() []string) {
			start := time.Now()
			ids := fn()
			elapsed := time.Since(start)
			metrics[name].add(ids, item.expectedID, byID, elapsed)
		}
		measure("baseline_bm25", func() []string {
			return resultIDs(engine.Search(ctx, all, item.text, search.Filter{Source: "memory", Limit: 10}))
		})
		measure("fts5_bm25", func() []string {
			candidates, err := source.CollectSearchCandidates(ctx, item.text, search.DefaultCandidateLimit)
			if err != nil {
				t.Fatalf("FTS candidate query failed: %v", err)
			}
			sort.SliceStable(candidates, func(i, j int) bool {
				if candidates[i].FTSBM25 == nil {
					return false
				}
				if candidates[j].FTSBM25 == nil {
					return true
				}
				if *candidates[i].FTSBM25 == *candidates[j].FTSBM25 {
					return candidates[i].ID < candidates[j].ID
				}
				return *candidates[i].FTSBM25 < *candidates[j].FTSBM25
			})
			return documentIDs(candidates, 10)
		})
		measure("d3_ranking", func() []string {
			results, err := searchService.Search(ctx, item.text, search.Filter{Source: "memory", Limit: 10}, source)
			if err != nil {
				t.Fatalf("D3 search failed: %v", err)
			}
			return resultIDs(results)
		})
		measure("recall_mmr", func() []string {
			result, err := recallService.Recall(ctx, item.text, 1000, recall.Options{Limit: 10})
			if err != nil {
				t.Fatalf("Recall failed: %v", err)
			}
			ids := make([]string, 0, len(result.Used))
			for _, used := range result.Used {
				ids = append(ids, used.ID)
			}
			return ids
		})
	}

	for _, name := range []string{"baseline_bm25", "fts5_bm25", "d3_ranking", "recall_mmr"} {
		m := metrics[name]
		t.Logf("%s queries=%d precision@5=%.4f ndcg@10=%.4f redundancy=%.4f p95=%s",
			name, len(queries), m.precision5/float64(len(queries)), m.ndcg10/float64(len(queries)),
			m.redundancy/float64(len(queries)), percentile95(m.latencies))
	}
}

type benchmarkQuery struct {
	text       string
	expectedID string
}

type benchmarkMetrics struct {
	precision5 float64
	ndcg10     float64
	redundancy float64
	latencies  []time.Duration
}

func (m *benchmarkMetrics) add(ids []string, expected string, docs map[string]search.Document, elapsed time.Duration) {
	m.latencies = append(m.latencies, elapsed)
	for i, id := range ids {
		if i < 5 && id == expected {
			m.precision5 += 0.2
		}
		if i < 10 && id == expected {
			m.ndcg10 += 1 / math.Log2(float64(i)+2)
		}
	}
	m.redundancy += meanPairwiseRedundancy(ids, docs)
}

type localFTSSource struct {
	db        *sql.DB
	documents map[string]search.Document
}

func (s *localFTSSource) CollectSearchCandidates(ctx context.Context, query string, limit int) ([]search.Document, error) {
	match := benchmarkFTSQuery(query)
	if match == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = search.DefaultCandidateLimit
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT d.id, bm25(project_decisions_fts, 10.0, 1.0)
FROM project_decisions_fts
JOIN project_decisions d ON d.id = project_decisions_fts.id
WHERE project_decisions_fts MATCH ?
  AND COALESCE(json_extract(d.payload, '$.state'), 'approved') NOT IN ('rejected', 'superseded')
ORDER BY bm25(project_decisions_fts, 10.0, 1.0), d.id
LIMIT ?;`, match, limit)
	if err != nil {
		return nil, fmt.Errorf("local benchmark FTS query: %w", err)
	}
	defer rows.Close()
	var docs []search.Document
	for rows.Next() {
		var id string
		var bm25 float64
		if err := rows.Scan(&id, &bm25); err != nil {
			return nil, err
		}
		doc, ok := s.documents[id]
		if !ok || doc.NeedsReview {
			continue
		}
		score := bm25
		doc.FTSBM25 = &score
		docs = append(docs, doc)
	}
	return docs, rows.Err()
}

func eligibleBenchmarkDecisions(decisions []project.Decision) []project.Decision {
	eligible := make([]project.Decision, 0, len(decisions))
	for _, decision := range decisions {
		state := decision.State
		if state == "" {
			state = project.MemoryStateApproved
		}
		if state != project.MemoryStateApproved || decision.NeedsReview {
			continue
		}
		decision.State = state
		eligible = append(eligible, decision)
	}
	return eligible
}

func benchmarkDocument(decision project.Decision) search.Document {
	return search.Document{
		ID: decision.ID, Source: "memory", Category: string(decision.Category),
		Title: decision.Title, Content: decision.Content, CreatedAt: decision.CreatedAt,
		State: string(decision.State), Importance: decision.Importance,
		AccessCount: decision.AccessCount, LastAccessedAt: decision.LastAccessedAt,
		NeedsReview: decision.NeedsReview, SupersededBy: decision.SupersededBy,
	}
}

func memoryPhraseQueries(decisions []project.Decision) []benchmarkQuery {
	queries := make([]benchmarkQuery, 0, len(decisions)*4)
	seen := make(map[string]struct{})
	add := func(text, id string) {
		text = strings.TrimSpace(text)
		key := strings.ToLower(text)
		if text == "" || len(search.QueryTerms(text)) < 2 {
			return
		}
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		queries = append(queries, benchmarkQuery{text: text, expectedID: id})
	}
	for _, decision := range decisions {
		add(decision.Title, decision.ID)
		words := benchmarkWords(decision.Content)
		if len(words) < 4 {
			words = benchmarkWords(decision.Title)
		}
		if len(words) < 4 {
			continue
		}
		starts := []int{0, len(words) / 3, (2 * len(words)) / 3, len(words) - 5}
		for _, start := range starts {
			start = max(0, min(start, len(words)-4))
			add(strings.Join(words[start:start+4], " "), decision.ID)
		}
	}
	return queries
}

func benchmarkWords(text string) []string {
	var words []string
	var current strings.Builder
	flush := func() {
		if current.Len() > 0 {
			words = append(words, current.String())
			current.Reset()
		}
	}
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			current.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return words
}

func benchmarkFTSQuery(query string) string {
	terms := search.QueryTerms(query)
	quoted := make([]string, 0, len(terms))
	for _, term := range terms {
		quoted = append(quoted, `"`+strings.ReplaceAll(term, `"`, `""`)+`"`)
	}
	return strings.Join(quoted, " OR ")
}

func resultIDs(results []search.Result) []string {
	ids := make([]string, 0, len(results))
	for _, result := range results {
		ids = append(ids, result.Document.ID)
	}
	return ids
}

func documentIDs(docs []search.Document, limit int) []string {
	if len(docs) > limit {
		docs = docs[:limit]
	}
	ids := make([]string, 0, len(docs))
	for _, doc := range docs {
		ids = append(ids, doc.ID)
	}
	return ids
}

func meanPairwiseRedundancy(ids []string, docs map[string]search.Document) float64 {
	if len(ids) < 2 {
		return 0
	}
	total, pairs := 0.0, 0
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			total += jaccardTerms(benchmarkWords(docs[ids[i]].Title+" "+docs[ids[i]].Content), benchmarkWords(docs[ids[j]].Title+" "+docs[ids[j]].Content))
			pairs++
		}
	}
	return total / float64(pairs)
}

func jaccardTerms(left, right []string) float64 {
	a, b := make(map[string]struct{}), make(map[string]struct{})
	for _, term := range left {
		a[term] = struct{}{}
	}
	for _, term := range right {
		b[term] = struct{}{}
	}
	if len(a)+len(b) == 0 {
		return 0
	}
	intersection := 0
	for term := range a {
		if _, ok := b[term]; ok {
			intersection++
		}
	}
	return float64(intersection) / float64(len(a)+len(b)-intersection)
}

func percentile95(values []time.Duration) time.Duration {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]time.Duration(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	index := int(math.Ceil(0.95*float64(len(sorted)))) - 1
	return sorted[max(0, min(index, len(sorted)-1))]
}
