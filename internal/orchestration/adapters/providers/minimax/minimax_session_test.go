package minimax_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/minimax"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// capturedMessages is the part of the MiniMax payload the tests assert on.
type capturedMessages struct {
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
}

// TestMiniMaxProviderReplaysHistory covers the degradation of a provider
// without a server-side session: the harness resends the thread so the model
// keeps the context of the conversation.
func TestMiniMaxProviderReplaysHistory(t *testing.T) {
	cases := []struct {
		name    string
		history []run_flow.Turn
		prompt  string
		want    []struct {
			role    string
			content string
		}
	}{
		{
			name:   "no history keeps today's payload",
			prompt: "say hi",
			want: []struct {
				role    string
				content string
			}{
				{role: "user", content: "say hi"},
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
				role    string
				content string
			}{
				{role: "user", content: "review my documentation"},
				{role: "assistant", content: "I read docs/pdd/README.md"},
				{role: "user", content: "what did we decide?"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var captured capturedMessages
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(`{
					"base_resp": {"status_code": 0, "status_msg": "success"},
					"choices": [{"message": {"role": "assistant", "content": "ok"}}],
					"usage": {"prompt_tokens": 12, "completion_tokens": 25, "total_tokens": 37}
				}`))
			}))
			defer server.Close()

			provider := &minimax.Provider{
				APIKey:     "test-key",
				BaseURL:    server.URL,
				HTTPClient: server.Client(),
			}

			resp, err := provider.Complete(context.Background(), run_flow.ProviderRequest{
				Model:   "MiniMax-Text-01",
				Prompt:  tc.prompt,
				History: tc.history,
			})
			if err != nil {
				t.Fatalf("Complete: %v", err)
			}
			if len(captured.Messages) != len(tc.want) {
				t.Fatalf("messages = %#v, want %d", captured.Messages, len(tc.want))
			}
			for i, want := range tc.want {
				got := captured.Messages[i]
				if got.Role != want.role || got.Content != want.content {
					t.Fatalf("message %d = %#v, want %#v", i, got, want)
				}
			}
			if resp.SessionID != "" {
				t.Fatalf("SessionID = %q, want empty: MiniMax has no server-side session", resp.SessionID)
			}
			if resp.SessionResumed {
				t.Fatal("SessionResumed = true: MiniMax has no server-side session")
			}
		})
	}
}
