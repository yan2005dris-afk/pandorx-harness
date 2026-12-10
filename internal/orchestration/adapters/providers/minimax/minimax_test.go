package minimax_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/minimax"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

func TestMiniMaxProviderComplete(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"base_resp": {"status_code": 0, "status_msg": "success"},
			"choices": [{"message": {"role": "assistant", "content": "export class CategoryService {}"}}],
			"usage": {"prompt_tokens": 12, "completion_tokens": 25, "total_tokens": 37}
		}`))
	}))
	defer server.Close()

	provider := &minimax.Provider{
		APIKey:     "test-key",
		BaseURL:    server.URL,
		HTTPClient: server.Client(),
	}

	if provider.Name() != "minimax" {
		t.Errorf("provider name = %s, want minimax", provider.Name())
	}

	resp, err := provider.Complete(context.Background(), run_flow.ProviderRequest{
		Model:  "MiniMax-Text-01",
		Prompt: "Generar servicio",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if resp.TokensIn != 12 || resp.TokensOut != 25 {
		t.Errorf("expected 12/25 tokens, got %d/%d", resp.TokensIn, resp.TokensOut)
	}
	if resp.Output != "export class CategoryService {}" {
		t.Errorf("unexpected output: %s", resp.Output)
	}
}

func TestMiniMaxProvider_CountChangedLines(t *testing.T) {
	p := &minimax.Provider{}
	if got := p.CountChangedLines("a\nb", "a\nb"); got != 0 {
		t.Errorf("CountChangedLines identical = %d, want 0", got)
	}
	if got := p.CountChangedLines("a\nb", "a\nb\nc\nd"); got != 2 {
		t.Errorf("CountChangedLines added = %d, want 2", got)
	}
	if got := p.CountChangedLines("alpha\nbeta", "alpha\ngamma"); got != 2 {
		t.Errorf("CountChangedLines same-size edit = %d, want 2", got)
	}
}
