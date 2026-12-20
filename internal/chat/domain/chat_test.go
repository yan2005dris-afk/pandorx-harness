package domain

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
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

// TestConversationIDIsStableAndScoped pins the identity contract of ADR 0041
// D1: the general thread keeps the historical workspace id, and a task
// conversation is deterministic and distinct.
func TestConversationIDIsStableAndScoped(t *testing.T) {
	const workspace = "/tmp/pandorx-project"

	general := ConversationID(workspace, "")
	legacy := "cs_" + fmt.Sprintf("%x", sha256.Sum256([]byte(workspace)))[:16]
	if general != legacy {
		t.Fatalf("the general thread is %q, want the historical %q: existing sessions would be orphaned", general, legacy)
	}
	if again := ConversationID(workspace, ""); again != general {
		t.Fatalf("the general thread is not deterministic: %q then %q", general, again)
	}

	first := ConversationID(workspace, TaskScope("task-1"))
	if first == general {
		t.Fatal("the task conversation collides with the general thread")
	}
	if again := ConversationID(workspace, TaskScope("task-1")); again != first {
		t.Fatalf("the task conversation is not deterministic: %q then %q", first, again)
	}
	if second := ConversationID(workspace, TaskScope("task-2")); second == first || second == general {
		t.Fatalf("task-2 collides: %q", second)
	}
	if other := ConversationID("/tmp/other", TaskScope("task-1")); other == first {
		t.Fatalf("the same task in another workspace collides: %q", other)
	}

	if got := TaskScope(""); got != "" {
		t.Fatalf("an empty task id is %q, want the general scope", got)
	}
	if got := TaskScope("task-1"); got != "task:task-1" {
		t.Fatalf("TaskScope = %q, want task:task-1", got)
	}
}

// TestChatSchemaVersionsAreReadable pins the payload compatibility of ADR
// 0041 D6: this build writes v4 and keeps reading v1, v2 and v3.
func TestChatSchemaVersionsAreReadable(t *testing.T) {
	for _, schema := range []string{"", ChatSchemaV1, ChatSchemaV2, ChatSchemaV3, ChatSchemaV4} {
		if !SupportedChatSchema(schema) {
			t.Errorf("schema %q is not readable", schema)
		}
	}
	if SupportedChatSchema("pandorx.chat/v99") {
		t.Error("an unknown schema is read")
	}
	if ChatSchema != ChatSchemaV4 {
		t.Errorf("this build writes %q, want v4", ChatSchema)
	}
}

// TestChatSessionTaskIdentityIsOptional pins that the identity of a session
// is written only when the caller knows it.
func TestChatSessionTaskIdentityIsOptional(t *testing.T) {
	general := ChatSession{ID: "cs_general", WorkspaceDir: "/tmp/work"}
	payload, _ := json.Marshal(general)
	if strings.Contains(string(payload), `"task_id"`) || strings.Contains(string(payload), `"lineage_id"`) {
		t.Errorf("the general session carries identity: %s", payload)
	}

	scoped := ChatSession{ID: "cs_task", WorkspaceDir: "/tmp/work", TaskID: "task-1", LineageID: "lin-1"}
	if err := scoped.Validate(); err != nil {
		t.Fatalf("a scoped session is invalid: %v", err)
	}
	payload, err := json.Marshal(scoped)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"task_id":"task-1"`, `"lineage_id":"lin-1"`} {
		if !strings.Contains(string(payload), want) {
			t.Errorf("the scoped session does not carry %s: %s", want, payload)
		}
	}
}

// TestChatSessionClosesItsProviderSessionOnce pins ADR 0048 D5-D6 at the
// owner: closing retires the handle with one tombstone, a closed handle is not
// effective, and closing twice is a no-op.
func TestChatSessionClosesItsProviderSessionOnce(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	owner := orchestration.SessionOwner{Kind: orchestration.SessionOwnerChat, ID: "cs_1"}
	sess := ChatSession{ID: "cs_1", WorkspaceDir: "/tmp/ws", ProviderSession: &orchestration.ProviderSession{
		ID: "provider-session-1", Provider: "claude", Model: "opus",
		OwnerKind: owner.Kind, OwnerID: owner.ID, OpenedAt: at,
	}}

	if !sess.CloseProviderSession(orchestration.SessionCloseCleared, at) {
		t.Fatal("closing an active session recorded nothing")
	}
	if sess.ProviderSession != nil || sess.ProviderSessionID != "" || sess.EffectiveProviderSession() != nil {
		t.Fatalf("session = (%+v, %q), want the handle removed and not effective", sess.ProviderSession, sess.ProviderSessionID)
	}
	if len(sess.ClosedProviderSessions) != 1 || sess.ClosedProviderSessions[0].Cause != orchestration.SessionCloseCleared {
		t.Fatalf("tombstones = %+v, want one cleared tombstone", sess.ClosedProviderSessions)
	}
	if sess.CloseProviderSession(orchestration.SessionCloseDeleted, at) || len(sess.ClosedProviderSessions) != 1 {
		t.Fatalf("a second close changed the ledger: %+v", sess.ClosedProviderSessions)
	}

	// A legacy handle is closed the same way, and writing it back after the
	// closure does not revive it.
	legacy := ChatSession{ID: "cs_2", WorkspaceDir: "/tmp/ws", ProviderSessionID: "legacy-1"}
	if !legacy.CloseProviderSession(orchestration.SessionCloseRequested, at) {
		t.Fatal("closing a legacy handle recorded nothing")
	}
	legacy.ProviderSessionID = "legacy-1"
	if legacy.EffectiveProviderSession() != nil {
		t.Fatal("a tombstoned legacy handle was revived")
	}
}
