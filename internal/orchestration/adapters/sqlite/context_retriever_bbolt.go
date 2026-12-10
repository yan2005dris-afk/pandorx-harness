package sqlite

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/search"
)

// ContextRetrieverBbolt collects documents across project memory and lineages,
// queries bounded sources, scores them with BM25, and renders a deterministic
// retrieved context block.
type ContextRetrieverBbolt struct {
	collectors []search.QueryDocumentSource
	limit      int
	maxBytes   int
}

var _ run_flow.ContextRetriever = (*ContextRetrieverBbolt)(nil)

// NewContextRetrieverBbolt builds a retriever over collectors.
func NewContextRetrieverBbolt(collectors ...search.QueryDocumentSource) *ContextRetrieverBbolt {
	return &ContextRetrieverBbolt{
		collectors: collectors,
		limit:      5,
		maxBytes:   4000,
	}
}

// RetrieveContext queries collectors with BM25 and returns formatted context.
func (r *ContextRetrieverBbolt) RetrieveContext(ctx context.Context, query string) (string, error) {
	if strings.TrimSpace(query) == "" {
		return "", nil
	}

	filter := search.Filter{
		Limit: r.limit,
	}
	results, err := search.NewMemorySearchService().Search(ctx, query, filter, r.collectors...)
	if err != nil && len(results) == 0 {
		// Keep retrieval fail-tolerant: a missing source must not stop the agent.
		return "", nil
	}
	if len(results) == 0 {
		return "", nil
	}

	// Deterministic ordering: score DESC, Document.ID ASC for ties
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Score != results[j].Score {
			return results[i].Score > results[j].Score
		}
		return results[i].Document.ID < results[j].Document.ID
	})

	var lines []string
	for _, res := range results {
		title := res.Document.Title
		if title == "" {
			title = res.Document.ID
		}
		src := res.Document.Source
		if src == "" {
			src = "memory"
		}
		cat := res.Document.Category
		if cat == "" {
			cat = "item"
		}
		snippet := res.Snippet
		if snippet != "" {
			lines = append(lines, fmt.Sprintf("- [%s/%s] %s — %s", src, cat, title, snippet))
		} else {
			lines = append(lines, fmt.Sprintf("- [%s/%s] %s", src, cat, title))
		}
	}

	block := strings.Join(lines, "\n")
	if len(block) > r.maxBytes {
		block = truncateOnLineBoundary(block, r.maxBytes)
	}

	return block, nil
}

// truncateOnLineBoundary truncates text to maxBytes without cutting through a line or UTF-8 rune.
func truncateOnLineBoundary(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}

	sub := text[:maxBytes]
	for !utf8.ValidString(sub) && len(sub) > 0 {
		sub = sub[:len(sub)-1]
	}

	lastNewline := strings.LastIndex(sub, "\n")
	if lastNewline > 0 {
		return strings.TrimSpace(sub[:lastNewline])
	}
	return strings.TrimSpace(sub)
}
