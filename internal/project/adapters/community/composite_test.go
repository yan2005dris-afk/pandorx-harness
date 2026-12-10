package community

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCompositeProviderSearchCommunity(t *testing.T) {
	tests := []struct {
		name            string
		ghStatus        int
		ghBody          string
		hnStatus        int
		hnBody          string
		wantErr         bool
		wantCount       int
		wantFirstSource string
	}{
		{
			name:     "merges GitHub Issues and Hacker News sorted by score",
			ghStatus: http.StatusOK,
			ghBody: `{"items":[
				{"title":"GH issue","body":"desc","html_url":"https://github.com/a/b/issues/1","state":"open","comments":12}
			]}`,
			hnStatus: http.StatusOK,
			hnBody: `{"hits":[
				{"objectID":"10","title":"HN story","url":"https://example.com/hn","points":99,"num_comments":20}
			]}`,
			wantCount:       2,
			wantFirstSource: "Hacker News",
		},
		{
			name:     "fail-soft when GitHub returns 429",
			ghStatus: http.StatusTooManyRequests,
			ghBody:   `{"message":"rate limit"}`,
			hnStatus: http.StatusOK,
			hnBody: `{"hits":[
				{"objectID":"11","title":"HN fallback","url":"https://example.com/fallback","points":50,"num_comments":5}
			]}`,
			wantCount:       1,
			wantFirstSource: "Hacker News",
		},
		{
			name:      "empty results from all providers is not an error",
			ghStatus:  http.StatusOK,
			ghBody:    `{"items":[]}`,
			hnStatus:  http.StatusOK,
			hnBody:    `{"hits":[]}`,
			wantCount: 0,
		},
		{
			name:     "all providers fail returns error",
			ghStatus: http.StatusTooManyRequests,
			ghBody:   `{"message":"rate limit"}`,
			hnStatus: http.StatusInternalServerError,
			hnBody:   `{"message":"boom"}`,
			wantErr:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GITHUB_TOKEN", "")

			ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.ghStatus)
				_, _ = w.Write([]byte(tc.ghBody))
			}))
			defer ghSrv.Close()

			hnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.hnStatus)
				_, _ = w.Write([]byte(tc.hnBody))
			}))
			defer hnSrv.Close()

			comp := NewComposite(
				5*time.Second,
				NewGitHubIssuesProvider(ghSrv.Client(), ghSrv.URL),
				NewHackerNewsProvider(hnSrv.Client(), hnSrv.URL),
			)

			findings, err := comp.SearchCommunity(context.Background(), "go concurrency")
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error when all providers fail, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("SearchCommunity: %v", err)
			}
			if len(findings) != tc.wantCount {
				t.Fatalf("len(findings) = %d, want %d", len(findings), tc.wantCount)
			}
			if tc.wantCount > 0 && findings[0].Community != tc.wantFirstSource {
				t.Errorf("first finding community = %q, want %q", findings[0].Community, tc.wantFirstSource)
			}
		})
	}
}
