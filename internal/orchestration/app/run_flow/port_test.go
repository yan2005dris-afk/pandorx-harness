package run_flow_test

import (
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// TestTurnCarriesRoleAndContent pins the shape of one exchange of a
// conversation. The harness owns the history and hands it to the provider
// whole: the provider decides whether it replays it or ignores it.
func TestTurnCarriesRoleAndContent(t *testing.T) {
	turn := run_flow.Turn{Role: "assistant", Content: "the plan is ready"}
	if turn.Role != "assistant" {
		t.Fatalf("Role = %q, want assistant", turn.Role)
	}
	if turn.Content != "the plan is ready" {
		t.Fatalf("Content = %q", turn.Content)
	}
}

// TestProviderRequestSessionIsOptional guards the backward compatibility of
// the port: a request built by the formal flow carries no session and no
// history, and every provider must keep answering exactly as before.
func TestProviderRequestSessionIsOptional(t *testing.T) {
	var req run_flow.ProviderRequest
	if req.SessionID != "" {
		t.Fatalf("SessionID = %q, want empty on the zero request", req.SessionID)
	}
	if req.History != nil {
		t.Fatalf("History = %#v, want nil on the zero request", req.History)
	}
}

// TestProviderRequestCarriesSessionAndHistory checks that the session fields
// travel with the request without disturbing the fields the formal flow
// already sets.
func TestProviderRequestCarriesSessionAndHistory(t *testing.T) {
	req := run_flow.ProviderRequest{
		Provider:  "claude",
		Model:     "opus-4",
		Prompt:    "what did we decide?",
		SessionID: "11111111-2222-4333-8444-555555555555",
		History: []run_flow.Turn{
			{Role: "user", Content: "review my documentation"},
			{Role: "assistant", Content: "I read docs/pdd/README.md"},
		},
	}
	if req.SessionID != "11111111-2222-4333-8444-555555555555" {
		t.Fatalf("SessionID = %q", req.SessionID)
	}
	if len(req.History) != 2 {
		t.Fatalf("History length = %d, want 2", len(req.History))
	}
	if req.History[0].Role != "user" || req.History[1].Role != "assistant" {
		t.Fatalf("History roles = %#v", req.History)
	}
	if req.Provider != "claude" || req.Model != "opus-4" || req.Prompt != "what did we decide?" {
		t.Fatalf("the session fields disturbed the existing fields: %#v", req)
	}
}

// TestProviderResponseReportsSession pins the output contract: the provider
// answers with the session it used, and says whether it opened it or
// continued it.
func TestProviderResponseReportsSession(t *testing.T) {
	var resp run_flow.ProviderResponse
	if resp.SessionID != "" {
		t.Fatalf("SessionID = %q, want empty on the zero response", resp.SessionID)
	}
	if resp.SessionResumed {
		t.Fatal("SessionResumed = true on the zero response")
	}

	resp.SessionID = "11111111-2222-4333-8444-555555555555"
	resp.SessionResumed = true
	if resp.SessionID == "" || !resp.SessionResumed {
		t.Fatalf("session fields not carried: %#v", resp)
	}
}
