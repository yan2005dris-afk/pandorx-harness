package gemini_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/gemini"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// capturedContents is the part of the Gemini payload the tests assert on.
type capturedContents struct {
	Contents []struct {
		Role  string `json:"role"`
		Parts []struct {
			Text string `json:"text"`
		} `json:"parts"`
	} `json:"contents"`
}

// TestGeminiProviderReplaysHistory covers the degradation of a provider
// without a server-side session: the harness resends the thread so the model
// keeps the context of the conversation. Gemini names the assistant turn
// "model".
func TestGeminiProviderReplaysHistory(t *testing.T) {
	cases := []struct {
		name    string
		history []run_flow.Turn
		prompt  string
		want    []struct {
			role string
			text string
		}
	}{
		{
			name:   "no history keeps today's payload",
			prompt: "say hi",
			want: []struct {
				role string
				text string
			}{
				{role: "", text: "say hi"},
			},
		},
		{
			name: "history is replayed in order",
			history: []run_flow.Turn{
				{Role: "user", Content: "review my documentation"},
				{Role: "assistant", Content: "I read docs/pdd/README.md"},
			},
			prompt: "what did we decide?",
			want: []struct {
				role string
				text string
			}{
				{role: "user", text: "review my documentation"},
				{role: "model", text: "I read docs/pdd/README.md"},
				{role: "user", text: "what did we decide?"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var captured capturedContents
			fakeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(`{
					"candidates": [{"content": {"parts": [{"text": "ok"}]}, "finishReason": "STOP"}],
					"usageMetadata": {"promptTokenCount": 25, "candidatesTokenCount": 10, "totalTokenCount": 35}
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

			resp, err := provider.Complete(context.Background(), run_flow.ProviderRequest{
				Model:   "gemini-2.5-flash",
				Prompt:  tc.prompt,
				History: tc.history,
			})
			if err != nil {
				t.Fatalf("Complete: %v", err)
			}
			if len(captured.Contents) != len(tc.want) {
				t.Fatalf("contents = %#v, want %d", captured.Contents, len(tc.want))
			}
			for i, want := range tc.want {
				got := captured.Contents[i]
				if got.Role != want.role {
					t.Fatalf("content %d role = %q, want %q", i, got.Role, want.role)
				}
				if len(got.Parts) != 1 || got.Parts[0].Text != want.text {
					t.Fatalf("content %d parts = %#v, want %q", i, got.Parts, want.text)
				}
			}
			if resp.SessionID != "" {
				t.Fatalf("SessionID = %q, want empty: Gemini has no server-side session", resp.SessionID)
			}
			if resp.SessionResumed {
				t.Fatal("SessionResumed = true: Gemini has no server-side session")
			}
		})
	}
}
