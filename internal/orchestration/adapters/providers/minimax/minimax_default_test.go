package minimax_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/minimax"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// TestTheDefaultModelIsAModelTheCatalogKnows proves that the model the
// adapter runs when the flow does not name one is a model MiniMax still
// serves.
//
// The adapter used to answer with `MiniMax-Text-01`, an id the provider
// retired: the failure arrives at the provider, with a message nobody can
// act on.
func TestTheDefaultModelIsAModelTheCatalogKnows(t *testing.T) {
	var body struct {
		Model string `json:"model"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"base_resp": {"status_code": 0, "status_msg": "success"},
			"choices": [{"message": {"role": "assistant", "content": "ok"}}],
			"usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}
		}`))
	}))
	defer server.Close()

	provider := &minimax.Provider{
		APIKey:     "test-key",
		BaseURL:    server.URL,
		HTTPClient: server.Client(),
	}
	if _, err := provider.Complete(context.Background(), run_flow.ProviderRequest{
		Prompt: "sin modelo",
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if body.Model == "" {
		t.Fatal("the adapter did not send a model")
	}
	known := false
	for _, entry := range governance.DefaultModelCatalog() {
		if entry.ID == body.Model {
			known = true
			break
		}
	}
	if !known {
		t.Fatalf("the adapter ran %q, which is not a model of the catalog", body.Model)
	}
}
