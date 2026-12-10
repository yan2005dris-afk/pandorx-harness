// Package domain contains the pure types for chat sessions and messages.
package domain

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// ChatSchema is the schema identifier carried by every chat message and
// session so consumers can validate the payload against a known shape.
const ChatSchema = "pandorx.chat/v1"

// ChatRole is the speaker of a chat message. Mirrors the canonical
// user/assistant/system roles used by every chat-style API.
type ChatRole string

const (
	ChatRoleUser      ChatRole = "user"
	ChatRoleAssistant ChatRole = "assistant"
	ChatRoleSystem    ChatRole = "system"
)

// IsValid reports whether r is one of the recognized ChatRole values.
func (r ChatRole) IsValid() bool {
	switch r {
	case ChatRoleUser, ChatRoleAssistant, ChatRoleSystem:
		return true
	}
	return false
}

// ChatMessage is one turn of a conversation between the user and the
// orchestrator agent. A Message with LineageID set is one that
// triggered (and finished) a multi-step run; the assistant message
// references the lineage so the UI can attach the live lineage panel.
type ChatMessage struct {
	Schema    string   `json:"schema"`
	ID        string   `json:"id"`
	SessionID string   `json:"session_id"`
	Role      ChatRole `json:"role"`
	Content   string   `json:"content"`
	LineageID string   `json:"lineage_id,omitempty"`
	// Provider, Model, TokensIn, TokensOut, CostUSD and DurationMs are
	// optional provenance for the provider turn that produced the message.
	// Messages persisted before provenance was recorded remain valid.
	Provider   string    `json:"provider,omitempty"`
	Model      string    `json:"model,omitempty"`
	TokensIn   int       `json:"tokens_in,omitempty"`
	TokensOut  int       `json:"tokens_out,omitempty"`
	CostUSD    float64   `json:"cost_usd,omitempty"`
	DurationMs int64     `json:"duration_ms,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// Validate enforces the invariants required for a chat message to be
// persisted. Used by ChatRepository.Save and by tests.
func (m *ChatMessage) Validate() error {
	if strings.TrimSpace(m.SessionID) == "" {
		return fmt.Errorf("chat message: session id is required")
	}
	if strings.TrimSpace(m.ID) == "" {
		return fmt.Errorf("chat message: message id is required")
	}
	if !m.Role.IsValid() {
		return fmt.Errorf("chat message: role %q is invalid", m.Role)
	}
	if strings.TrimSpace(m.Content) == "" {
		return fmt.Errorf("chat message: content cannot be empty")
	}
	if m.CreatedAt.IsZero() {
		return fmt.Errorf("chat message: created_at is required")
	}
	return nil
}

// ChatSession is the durable conversation that belongs to one workspace.
// v0.1 keeps one session per workspace; multi-thread sessions are deferred.
type ChatSession struct {
	Schema       string `json:"schema"`
	ID           string `json:"id"`
	WorkspaceDir string `json:"workspace_dir"`
	// ProviderSessionID is the provider-owned handle for this conversation.
	// It is optional so sessions stored before provider handles existed
	// remain readable.
	ProviderSessionID string    `json:"provider_session_id,omitempty"`
	UpdatedAt         time.Time `json:"updated_at"`
	MessageCount      int       `json:"message_count"`
}

// Validate enforces the invariants for a ChatSession.
func (s *ChatSession) Validate() error {
	if strings.TrimSpace(s.ID) == "" {
		return fmt.Errorf("chat session: id is required")
	}
	if strings.TrimSpace(s.WorkspaceDir) == "" {
		return fmt.Errorf("chat session: workspace dir is required")
	}
	return nil
}

// NewChatMessageID returns a unique chat message id with the "cm_" prefix.
func NewChatMessageID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "cm_" + hex.EncodeToString(b[:]), nil
}

// NewChatSessionID returns a unique chat session id with the "cs_" prefix.
func NewChatSessionID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "cs_" + hex.EncodeToString(b[:]), nil
}
