package context7

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestResolveAndFetchTwoSteps pins the two-step HTTP flow: resolve then query.
func TestResolveAndFetchTwoSteps(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v2/libs/search", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("query") != "bbolt" {
			t.Errorf("query = %q, want bbolt", r.URL.Query().Get("query"))
		}
		_, _ = w.Write([]byte(`{"results":[{"id":"/go.etcd.io/bbolt"}]}`))
	})
	mux.HandleFunc("/api/v2/context", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("libraryId") != "/go.etcd.io/bbolt" {
			t.Errorf("libraryId = %q", r.URL.Query().Get("libraryId"))
		}
		_, _ = w.Write([]byte(`{"context":"# bbolt docs"}`))
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	p := NewWith(server.Client(), server.URL)
	doc, err := p.ResolveAndFetch(context.Background(), "bbolt")
	if err != nil {
		t.Fatalf("ResolveAndFetch: %v", err)
	}
	if doc.LibraryID != "/go.etcd.io/bbolt" || doc.Technology != "bbolt" || doc.Content != "# bbolt docs" {
		t.Fatalf("doc = %+v", doc)
	}
	if doc.CachedAt.IsZero() {
		t.Fatal("CachedAt not set")
	}
}

// TestResolveNoLibraryIsAnError pins fail-soft inputs: unknown tech is an
// error the use case turns into a warning, not an empty doc.
func TestResolveNoLibraryIsAnError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v2/libs/search", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"results":[]}`))
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	p := NewWith(server.Client(), server.URL)
	if _, err := p.ResolveAndFetch(context.Background(), "does-not-exist"); err == nil {
		t.Fatal("expected an error for an unknown library")
	} else if !strings.Contains(err.Error(), "no library found") {
		t.Fatalf("error = %q, want it to name the miss", err.Error())
	}
}

// TestResolveHTTPFailureIsAnError pins network/quota failure as error.
func TestResolveHTTPFailureIsAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	p := NewWith(server.Client(), server.URL)
	if _, err := p.ResolveAndFetch(context.Background(), "bbolt"); err == nil {
		t.Fatal("expected an error on HTTP 429")
	} else if !strings.Contains(err.Error(), "429") {
		t.Fatalf("error = %q, want the status code", err.Error())
	}
}
