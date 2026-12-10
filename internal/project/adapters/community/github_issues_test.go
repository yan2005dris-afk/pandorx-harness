package community

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGitHubIssuesProviderSearchCommunity(t *testing.T) {
	tests := []struct {
		name           string
		token          string
		statusCode     int
		body           string
		wantErr        bool
		wantCount      int
		wantAuthHeader string
		wantTitle      string
		wantURL        string
		wantScore      int
	}{
		{
			name:       "success without token",
			token:      "",
			statusCode: http.StatusOK,
			body: `{"items":[
				{"title":"SQLite busy error under concurrency",
				 "body":"When two goroutines write at once, SQLite returns SQLITE_BUSY.",
				 "html_url":"https://github.com/org/repo/issues/42",
				 "state":"closed",
				 "comments":15}
			]}`,
			wantCount:      1,
			wantAuthHeader: "",
			wantTitle:      "SQLite busy error under concurrency",
			wantURL:        "https://github.com/org/repo/issues/42",
			wantScore:      15,
		},
		{
			name:       "success with GITHUB_TOKEN",
			token:      "ghp_test_secret_token",
			statusCode: http.StatusOK,
			body: `{"items":[
				{"title":"Auth issue",
				 "body":"Body text",
				 "html_url":"https://github.com/org/repo/issues/7",
				 "state":"open",
				 "comments":3}
			]}`,
			wantCount:      1,
			wantAuthHeader: "Bearer ghp_test_secret_token",
			wantTitle:      "Auth issue",
			wantURL:        "https://github.com/org/repo/issues/7",
			wantScore:      3,
		},
		{
			name:       "empty results",
			token:      "",
			statusCode: http.StatusOK,
			body:       `{"items":[]}`,
			wantCount:  0,
		},
		{
			name:       "rate limited 429",
			token:      "",
			statusCode: http.StatusTooManyRequests,
			body:       `{"message":"API rate limit exceeded"}`,
			wantErr:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GITHUB_TOKEN", tc.token)

			var gotAccept, gotUA, gotAuth, gotQuery, gotPerPage string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/search/issues" {
					t.Errorf("path = %q, want /search/issues", r.URL.Path)
				}
				gotAccept = r.Header.Get("Accept")
				gotUA = r.Header.Get("User-Agent")
				gotAuth = r.Header.Get("Authorization")
				gotQuery = r.URL.Query().Get("q")
				gotPerPage = r.URL.Query().Get("per_page")
				w.WriteHeader(tc.statusCode)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			p := NewGitHubIssuesProvider(srv.Client(), srv.URL)
			findings, err := p.SearchCommunity(context.Background(), "sqlite busy")

			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("SearchCommunity: %v", err)
			}
			if gotAccept != "application/vnd.github+json" {
				t.Errorf("Accept = %q, want application/vnd.github+json", gotAccept)
			}
			if gotUA != "pandorx" {
				t.Errorf("User-Agent = %q, want pandorx", gotUA)
			}
			if gotAuth != tc.wantAuthHeader {
				t.Errorf("Authorization = %q, want %q", gotAuth, tc.wantAuthHeader)
			}
			if gotQuery != "sqlite busy is:issue" {
				t.Errorf("q = %q, want %q", gotQuery, "sqlite busy is:issue")
			}
			if gotPerPage != "3" {
				t.Errorf("per_page = %q, want 3", gotPerPage)
			}
			if len(findings) != tc.wantCount {
				t.Fatalf("len(findings) = %d, want %d", len(findings), tc.wantCount)
			}
			if tc.wantCount > 0 {
				f := findings[0]
				if f.Community != "GitHub Issues" {
					t.Errorf("Community = %q, want GitHub Issues", f.Community)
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
				if !strings.Contains(f.Solution, tc.wantURL) {
					t.Errorf("Solution = %q, want it to include %q", f.Solution, tc.wantURL)
				}
			}
		})
	}
}
