package knowledge

import (
	"context"
	"errors"
	"testing"
)

type fixtureFreeSearch struct {
	t   *testing.T
	err error
}

func (s fixtureFreeSearch) SearchFree(_ context.Context, query string, limit int) ([]SearchResult, error) {
	s.t.Helper()
	if query != "fixture" || limit != 5 {
		s.t.Fatalf("query=%q limit=%d", query, limit)
	}
	return []SearchResult{{ID: "match"}}, s.err
}

func TestCombineSearch(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		err           error
		wantMatches   int
	}{
		{"cascade and full text", "tiered", nil, 1},
		{"full text only", "", nil, 1},
		{"index failure preserves cascade", "tiered", errors.New("fixture"), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := CombineSearch(t.Context(), "fixture", TieredResult{Content: tc.content}, fixtureFreeSearch{t, tc.err})
			if len(out.Matches) != tc.wantMatches || (tc.content != "") != (out.TieredResult != nil) {
				t.Fatalf("%+v", out)
			}
			if out.TieredResult != nil && out.TieredResult.Content != tc.content {
				t.Fatalf("tiered=%+v", out.TieredResult)
			}
		})
	}
}
