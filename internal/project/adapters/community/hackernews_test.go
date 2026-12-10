package community

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHackerNewsProviderSearchCommunity(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		body       string
		wantErr    bool
		wantCount  int
		wantTitle  string
		wantURL    string
		wantScore  int
	}{
		{
			name:       "success with external story url",
			statusCode: http.StatusOK,
			body: `{"hits":[
				{"objectID":"12345","title":"Show HN: Pure Go SQLite",
				 "url":"https://example.com/sqlite-go","points":250,"num_comments":88,
				 "story_text":""}
			]}`,
			wantCount: 1,
			wantTitle: "Show HN: Pure Go SQLite",
			wantURL:   "https://example.com/sqlite-go",
			wantScore: 250,
		},
		{
			name:       "fallback to HN item url when story url is empty",
			statusCode: http.StatusOK,
			body: `{"hits":[
				{"objectID":"98765","title":"Ask HN: Best Go CLI patterns?",
				 "url":"","points":45,"num_comments":31,
				 "story_text":"<p>Looking for <b>clean</b> patterns.</p>"}
			]}`,
			wantCount: 1,
			wantTitle: "Ask HN: Best Go CLI patterns?",
			wantURL:   "https://news.ycombinator.com/item?id=98765",
			wantScore: 45,
		},
		{
			name:       "empty results",
			statusCode: http.StatusOK,
			body:       `{"hits":[]}`,
			wantCount:  0,
		},
		{
			name:       "rate limited 429",
			statusCode: http.StatusTooManyRequests,
			body:       `{"message":"rate limit"}`,
			wantErr:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotQuery, gotTags, gotHitsPerPage string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/search" {
					t.Errorf("path = %q, want /api/v1/search", r.URL.Path)
				}
				gotQuery = r.URL.Query().Get("query")
				gotTags = r.URL.Query().Get("tags")
				gotHitsPerPage = r.URL.Query().Get("hitsPerPage")
				w.WriteHeader(tc.statusCode)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			p := NewHackerNewsProvider(srv.Client(), srv.URL)
			findings, err := p.SearchCommunity(context.Background(), "go sqlite")

			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("SearchCommunity: %v", err)
			}
			if gotQuery != "go sqlite" {
				t.Errorf("query = %q, want go sqlite", gotQuery)
			}
			if gotTags != "story" {
				t.Errorf("tags = %q, want story", gotTags)
			}
			if gotHitsPerPage != "3" {
				t.Errorf("hitsPerPage = %q, want 3", gotHitsPerPage)
			}
			if len(findings) != tc.wantCount {
				t.Fatalf("len(findings) = %d, want %d", len(findings), tc.wantCount)
			}
			if tc.wantCount > 0 {
				f := findings[0]
				if f.Community != "Hacker News" {
					t.Errorf("Community = %q, want Hacker News", f.Community)
				}
				if f.Title != tc.wantTitle {
					t.Errorf("Title = %q, want %q", f.Title, tc.wantTitle)
				}
				if f.SourceURL != tc.wantURL {
					t.Errorf("SourceURL = %q, want %q", f.SourceURL, tc.wantURL)
				}
				if f.Score != tc.wantScore {
					t.Errorf("Score = %d, want %d", f.Score, tc.wantScore)
				}
				if strings.Contains(f.Problem, "<") {
					t.Errorf("Problem contains HTML: %q", f.Problem)
				}
			}
		})
	}
}
