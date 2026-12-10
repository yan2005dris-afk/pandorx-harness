package community

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// stackExchangeMux serves the two-step Stack Exchange flow: search then the
// top answer of the first question.
func stackExchangeMux(t *testing.T) *http.ServeMux {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/2.3/search/advanced", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("q"); got != "bbolt update conflict" {
			t.Errorf("q = %q", got)
		}
		if got := r.URL.Query().Get("site"); got != "stackoverflow" {
			t.Errorf("site = %q", got)
		}
		_, _ = w.Write([]byte(`{"items":[
			{"question_id":1,"title":"bbolt update returns ErrTimeout",
			 "link":"https://stackoverflow.com/questions/1/bbolt","score":42,
			 "body":"<p>My <code>db.Update</code> returns <code>ErrTimeout</code> under load &amp; retries.</p>"}
		]}`))
	})
	mux.HandleFunc("/2.3/questions/1/answers", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("sort"); got != "votes" {
			t.Errorf("sort = %q", got)
		}
		_, _ = w.Write([]byte(`{"items":[{"body":"<p>Use a <b>single writer</b> goroutine.</p>"}]}`))
	})
	return mux
}

// redditMux serves Reddit's public search shape.
func redditMux(t *testing.T) *http.ServeMux {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/search.json", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("q"); got != "bbolt update conflict" {
			t.Errorf("q = %q", got)
		}
		_, _ = w.Write([]byte(`{"data":{"children":[
			{"data":{"title":"pandorx bbolt writer tips",
			 "selftext":"Serialize writers.\n\n` + "```go\\nvar _ = 1\\n```" + `",
			 "permalink":"/r/golang/comments/abc/pandorx/","score":7,"subreddit":"golang"}}
		]}}`))
	})
	return mux
}

// TestSearchCommunityMergesBothSources pins the WU2 acceptance: findings
// from both communities, synthesized without HTML noise, best first.
func TestSearchCommunityMergesBothSources(t *testing.T) {
	so := httptest.NewServer(stackExchangeMux(t))
	defer so.Close()
	rd := httptest.NewServer(redditMux(t))
	defer rd.Close()

	p := NewWith(so.Client(), so.URL, rd.URL)
	findings, err := p.SearchCommunity(context.Background(), "bbolt update conflict")
	if err != nil {
		t.Fatalf("SearchCommunity: %v", err)
	}
	if len(findings) != 2 {
		t.Fatalf("findings = %d, want 2", len(findings))
	}

	// Score 42 (StackOverflow) outranks 7 (Reddit).
	first := findings[0]
	if first.Community != "StackOverflow" || first.Score != 42 {
		t.Fatalf("first = %+v, want StackOverflow/42", first)
	}
	if strings.Contains(first.Problem, "<") || strings.Contains(first.Problem, "&amp;") {
		t.Fatalf("problem carries HTML noise: %q", first.Problem)
	}
	if !strings.Contains(first.Problem, "ErrTimeout") || !strings.Contains(first.Problem, "&") {
		t.Fatalf("problem = %q, want the decoded body", first.Problem)
	}
	if !strings.Contains(first.Solution, "single writer") || strings.Contains(first.Solution, "<b>") {
		t.Fatalf("solution = %q, want stripped answer", first.Solution)
	}
	if first.SourceURL != "https://stackoverflow.com/questions/1/bbolt" {
		t.Fatalf("source = %q", first.SourceURL)
	}

	second := findings[1]
	if second.Community != "Reddit" || second.Score != 7 {
		t.Fatalf("second = %+v, want Reddit/7", second)
	}
	if !strings.HasPrefix(second.SourceURL, "https://www.reddit.com/r/golang/") {
		t.Fatalf("reddit source = %q", second.SourceURL)
	}
	for _, f := range findings {
		if f.Query != "bbolt update conflict" {
			t.Fatalf("finding query = %q, want the searched query", f.Query)
		}
	}
}

// TestSearchCommunitySurvivesOneProviderDown pins fail-soft: a provider
// failure returns what the other produced, without an error.
func TestSearchCommunitySurvivesOneProviderDown(t *testing.T) {
	so := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer so.Close()
	rd := httptest.NewServer(redditMux(t))
	defer rd.Close()

	p := NewWith(so.Client(), so.URL, rd.URL)
	findings, err := p.SearchCommunity(context.Background(), "bbolt update conflict")
	if err != nil {
		t.Fatalf("SearchCommunity: %v, want fail-soft partial results", err)
	}
	if len(findings) != 1 || findings[0].Community != "Reddit" {
		t.Fatalf("findings = %+v, want the Reddit result", findings)
	}
}

// TestSearchCommunityBothProvidersFailIsAnError pins the only hard-failure
// path: nothing to return and both sources down.
func TestSearchCommunityBothProvidersFailIsAnError(t *testing.T) {
	so := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer so.Close()
	rd := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer rd.Close()

	p := NewWith(so.Client(), so.URL, rd.URL)
	if _, err := p.SearchCommunity(context.Background(), "q"); err == nil {
		t.Fatal("expected an error when both providers fail")
	} else if !strings.Contains(err.Error(), "stackoverflow") || !strings.Contains(err.Error(), "reddit") {
		t.Fatalf("error = %q, want it to name both sources", err.Error())
	}
}

// TestSearchCommunityEmptyResultsIsNotAnError pins the quiet path: both
// providers answer, nobody has the question.
func TestSearchCommunityEmptyResultsIsNotAnError(t *testing.T) {
	so := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer so.Close()
	rd := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"children":[]}}`))
	}))
	defer rd.Close()

	p := NewWith(so.Client(), so.URL, rd.URL)
	findings, err := p.SearchCommunity(context.Background(), "q")
	if err != nil {
		t.Fatalf("SearchCommunity: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("findings = %+v, want empty", findings)
	}
}

// TestStripHTML pins the extractor contract: tags gone, entities decoded,
// paragraphs preserved.
func TestStripHTML(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"paragraphs", "<p>one</p><p>two</p>", "one\n\ntwo"},
		{"inline code", "use <code>db.Update</code> now", "use db.Update now"},
		{"entities", "a &amp; b &lt;c&gt; &#39;d&#39;", "a & b <c> 'd'"},
		{"script removed", "<p>ok</p><script>alert(1)</script>", "ok"},
		{"empty", "   ", ""},
	}
	for _, tc := range cases {
		if got := stripHTML(tc.in); got != tc.want {
			t.Fatalf("%s: stripHTML(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}

// TestTruncateRunes pins the bounded cache entry: long bodies are cut with
// an ellipsis, short ones untouched.
func TestTruncateRunes(t *testing.T) {
	if got := truncateRunes("short", 10); got != "short" {
		t.Fatalf("got %q", got)
	}
	got := truncateRunes(strings.Repeat("x", 20), 5)
	if got != "xxxxx…" || len([]rune(got)) != 6 {
		t.Fatalf("got %q, want 5 runes plus ellipsis", got)
	}
}
