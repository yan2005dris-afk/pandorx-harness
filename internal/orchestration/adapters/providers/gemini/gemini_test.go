package gemini_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/gemini"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

func TestGeminiProvider_HTTPStrategy(t *testing.T) {
	fakeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"candidates": [
				{
					"content": {
						"parts": [{"text": "const ping = () => 'pong';"}]
					},
					"finishReason": "STOP"
				}
			],
			"usageMetadata": {
				"promptTokenCount": 25,
				"candidatesTokenCount": 10,
				"totalTokenCount": 35
			}
		}`))
	}))
	defer fakeServer.Close()

	strategy := &gemini.HTTPAPIStrategy{
		APIKey: "fake-key",
		HTTPClient: &http.Client{
			Transport: &mockTransport{targetURL: fakeServer.URL},
		},
	}

	provider := gemini.New(strategy)

	if provider.Name() != "gemini" {
		t.Fatalf("expected name gemini, got %s", provider.Name())
	}

	resp, err := provider.Complete(context.Background(), run_flow.ProviderRequest{
		Model:  "gemini-2.5-flash",
		Prompt: "Implement ping endpoint",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if resp.Output != "const ping = () => 'pong';" {
		t.Errorf("unexpected output: %q", resp.Output)
	}
	if resp.TokensIn != 25 || resp.TokensOut != 10 {
		t.Errorf("expected 25 in and 10 out, got %d, %d", resp.TokensIn, resp.TokensOut)
	}
	if resp.CostUSD <= 0 {
		t.Errorf("expected positive cost calculation, got %f", resp.CostUSD)
	}
}

type mockTransport struct {
	targetURL string
}

func (m *mockTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	parsedURL, _ := http.NewRequest(req.Method, m.targetURL, req.Body)
	parsedURL.Header = req.Header
	return http.DefaultTransport.RoundTrip(parsedURL)
}

func TestGeminiProvider_CountChangedLines(t *testing.T) {
	p := gemini.New(nil)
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
