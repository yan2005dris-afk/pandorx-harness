package knowledge

import (
	"context"
	"strings"
)

type FreeSearcher interface {
	SearchFree(context.Context, string, int) ([]SearchResult, error)
}
type SearchResponse struct {
	TieredResult *TieredResult  `json:"tiered_result,omitempty"`
	Matches      []SearchResult `json:"matches,omitempty"`
	SearchEngine string         `json:"search_engine"` // "hybrid" | "bm25"
	Notice       string         `json:"notice,omitempty"`
}

// CombineSearch preserves a cascade hit when the optional full-text index is unavailable.
func CombineSearch(ctx context.Context, query string, tiered TieredResult, searcher FreeSearcher) SearchResponse {
	out := SearchResponse{SearchEngine: "bm25", Notice: "Search using SQLite FTS5 BM25"}
	if strings.TrimSpace(tiered.Content) != "" {
		out.TieredResult = &tiered
	}
	if searcher != nil {
		matches, err := searcher.SearchFree(ctx, query, 5)
		if err == nil {
			out.Matches = matches
		}
	}
	return out
}
