package domain

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestChatMessageValidation(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*ChatMessage)
		wantErr string
	}{
		{"valid user", func(m *ChatMessage) {}, ""},
		{"missing session id", func(m *ChatMessage) { m.SessionID = "" }, "session id"},
		{"missing message id", func(m *ChatMessage) { m.ID = "" }, "message id"},
		{"missing content", func(m *ChatMessage) { m.Content = "" }, "content"},
		{"whitespace content", func(m *ChatMessage) { m.Content = "   " }, "content"},
		{"unknown role", func(m *ChatMessage) { m.Role = ChatRole("alien") }, "role"},
		{"missing role", func(m *ChatMessage) { m.Role = "" }, "role"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg := ChatMessage{
				ID:        "m1",
				SessionID: "s1",
				Role:      ChatRoleUser,
				Content:   "hello",
				CreatedAt: time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC),
			}
			tc.mutate(&msg)
			err := msg.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected %q in error, got: %v", tc.wantErr, err)
			}
		})
	}
}

func TestChatSessionValidation(t *testing.T) {
	s := ChatSession{ID: "s1", WorkspaceDir: "/tmp/work"}
	if err := s.Validate(); err != nil {
		t.Fatalf("valid session rejected: %v", err)
	}

	bad := ChatSession{ID: "", WorkspaceDir: "/tmp/work"}
	if err := bad.Validate(); err == nil {
		t.Fatalf("expected error on empty session id")
	}

	bad2 := ChatSession{ID: "s1", WorkspaceDir: ""}
	if err := bad2.Validate(); err == nil {
		t.Fatalf("expected error on empty workspace dir")
	}
}

func TestChatMessageProvenanceIsOptional(t *testing.T) {
	base := ChatMessage{
		ID:        "m1",
		SessionID: "s1",
		Role:      ChatRoleAssistant,
		Content:   "hello",
		CreatedAt: time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC),
	}
	cases := []struct {
		name       string
		mutate     func(*ChatMessage)
		wantJSON   []string
		wantAbsent []string
	}{
		{
			name: "without provenance",
			mutate: func(*ChatMessage) {
			},
			wantAbsent: []string{
				`"provider"`,
				`"model"`,
				`"tokens_in"`,
				`"tokens_out"`,
				`"cost_usd"`,
				`"duration_ms"`,
			},
		},
		{
			name: "with provenance",
			mutate: func(m *ChatMessage) {
				m.Provider = "claude"
				m.Model = "claude-sonnet"
				m.TokensIn = 12
				m.TokensOut = 34
				m.CostUSD = 0.25
				m.DurationMs = 987
			},
			wantJSON: []string{
				`"provider":"claude"`,
				`"model":"claude-sonnet"`,
				`"tokens_in":12`,
				`"tokens_out":34`,
				`"cost_usd":0.25`,
				`"duration_ms":987`,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg := base
			tc.mutate(&msg)
			if err := msg.Validate(); err != nil {
				t.Fatalf("Validate() unexpected error: %v", err)
			}

			payload, err := json.Marshal(msg)
			if err != nil {
				t.Fatalf("json.Marshal() error: %v", err)
			}
			for _, want := range tc.wantJSON {
				if !strings.Contains(string(payload), want) {
					t.Errorf("JSON %s does not contain %s", payload, want)
				}
			}
			for _, absent := range tc.wantAbsent {
				if strings.Contains(string(payload), absent) {
					t.Errorf("JSON %s unexpectedly contains %s", payload, absent)
				}
			}
		})
	}
}

func TestChatSessionProviderSessionIDIsOptional(t *testing.T) {
	cases := []struct {
		name       string
		sessionID  string
		wantJSON   string
		wantAbsent bool
	}{
		{
			name:       "without provider session id",
			sessionID:  "",
			wantAbsent: true,
		},
		{
			name:      "with provider session id",
			sessionID: "provider-session-1",
			wantJSON:  `"provider_session_id":"provider-session-1"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sess := ChatSession{
				ID:                "s1",
				WorkspaceDir:      "/tmp/work",
				ProviderSessionID: tc.sessionID,
			}
			if err := sess.Validate(); err != nil {
				t.Fatalf("Validate() unexpected error: %v", err)
			}

			payload, err := json.Marshal(sess)
			if err != nil {
				t.Fatalf("json.Marshal() error: %v", err)
			}
			if tc.wantAbsent && strings.Contains(string(payload), `"provider_session_id"`) {
				t.Errorf("JSON %s unexpectedly contains provider_session_id", payload)
			}
			if tc.wantJSON != "" && !strings.Contains(string(payload), tc.wantJSON) {
				t.Errorf("JSON %s does not contain %s", payload, tc.wantJSON)
			}
		})
	}
}

func TestNewChatMessageAndSessionID(t *testing.T) {
	a, err := NewChatMessageID()
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewChatMessageID()
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatalf("expected unique message ids, got duplicate %q", a)
	}
	if !strings.HasPrefix(a, "cm_") {
		t.Fatalf("message id missing prefix: %q", a)
	}

	sa, err := NewChatSessionID()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(sa, "cs_") {
		t.Fatalf("session id missing prefix: %q", sa)
	}
}
