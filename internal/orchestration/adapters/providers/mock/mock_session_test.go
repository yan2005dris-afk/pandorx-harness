package mock_test

import (
	"context"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/mock"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// TestMockProviderRecordsSession covers the test double: it records the
// session it was given and answers with the session it used, so the
// acceptance test can assert that the harness reuses one session.
func TestMockProviderRecordsSession(t *testing.T) {
	cases := []struct {
		name           string
		configured     string
		requested      string
		wantSession    string
		wantResumed    bool
		wantLastRecord string
	}{
		{
			name:        "no session declared",
			wantSession: "",
			wantResumed: false,
		},
		{
			name:           "first turn opens the session",
			configured:     "session-1",
			wantSession:    "session-1",
			wantResumed:    false,
			wantLastRecord: "",
		},
		{
			name:           "later turn resumes the session",
			configured:     "session-1",
			requested:      "session-1",
			wantSession:    "session-1",
			wantResumed:    true,
			wantLastRecord: "session-1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := mock.New()
			p.SessionID = tc.configured

			resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
				Prompt:    "say hi",
				SessionID: tc.requested,
			})
			if err != nil {
				t.Fatalf("Complete: %v", err)
			}
			if resp.SessionID != tc.wantSession {
				t.Fatalf("SessionID = %q, want %q", resp.SessionID, tc.wantSession)
			}
			if resp.SessionResumed != tc.wantResumed {
				t.Fatalf("SessionResumed = %t, want %t", resp.SessionResumed, tc.wantResumed)
			}
			if p.LastSessionID != tc.wantLastRecord {
				t.Fatalf("LastSessionID = %q, want %q", p.LastSessionID, tc.wantLastRecord)
			}
		})
	}
}

// TestMockProviderRecordsHistory covers the other half of the double: the
// history the harness sends is recorded, so a test can assert that the
// thread was replayed.
func TestMockProviderRecordsHistory(t *testing.T) {
	p := mock.New()
	history := []run_flow.Turn{
		{Role: "user", Content: "review my documentation"},
		{Role: "assistant", Content: "I read docs/pdd/README.md"},
	}
	if _, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Prompt:  "what did we decide?",
		History: history,
	}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if len(p.LastHistory) != len(history) {
		t.Fatalf("LastHistory = %#v, want %#v", p.LastHistory, history)
	}
	for i, want := range history {
		if p.LastHistory[i] != want {
			t.Fatalf("history %d = %#v, want %#v", i, p.LastHistory[i], want)
		}
	}
}
