// Package domain contains the pure types for chat sessions and messages.
package chat

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

// Chat payload schema identifiers. The schema is the payload version, not the
// SQLite schema: v1 is the original message/session payload, v2 adds the
// optional task identity to messages, v3 adds the optional task identity to
// sessions, and v4 adds the optional provider session identity to sessions. A
// payload without a schema was written before versioning existed and is read
// as v1.
const (
	ChatSchemaV1 = "pandorx.chat/v1"
	ChatSchemaV2 = "pandorx.chat/v2"
	ChatSchemaV3 = "pandorx.chat/v3"
	ChatSchemaV4 = "pandorx.chat/v4"
	// ChatSchema is the payload schema written by this build.
	ChatSchema = ChatSchemaV4
)

// SupportedChatSchema reports whether schema names a payload shape this build
// can read. Readers accept the legacy versions so sessions stored by older
// builds keep opening; writers emit ChatSchema.
func SupportedChatSchema(schema string) bool {
	switch schema {
	case "", ChatSchemaV1, ChatSchemaV2, ChatSchemaV3, ChatSchemaV4:
		return true
	default:
		return false
	}
}

// taskScopePrefix marks a conversation scope that belongs to one task.
const taskScopePrefix = "task:"

// TaskScope names the conversation of one task. An empty task id is the
// general thread of the workspace: no task is invented for a conversation
// that does not have one.
func TaskScope(taskID string) string {
	if taskID == "" {
		return ""
	}
	return taskScopePrefix + taskID
}

// ConversationID is the deterministic identity of the conversation of a
// workspace scope (ADR 0041 D1). The empty scope is the general thread and
// keeps the historical id cs_<sha256(workspace)[:8]>, so existing sessions stay
// where they are and are never renamed (D2). Any other scope is derived from
// workspace + "\x00" + scope, so task threads cannot collide with it or with
// each other.
func ConversationID(workspace, scope string) string {
	key := workspace
	if scope != "" {
		key += "\x00" + scope
	}
	sum := sha256.Sum256([]byte(key))
	return "cs_" + hex.EncodeToString(sum[:8])
}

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

// CompactionRef is the provenance of a compaction artifact: the range it
// replaces in the replay view and the budget it was applied under. It stores
// references and hashes, never the content of its sources (ADR 0045 D4).
type CompactionRef struct {
	// Replaces lists the ids of the turns the artifact replaces, in order.
	Replaces []string `json:"replaces"`
	// SourceHashes is the content hash of each replaced turn, parallel to
	// Replaces.
	SourceHashes []string `json:"source_hashes,omitempty"`
	// TokensBefore and TokensAfter size the replaced range and the artifact
	// with the same estimator.
	TokensBefore int `json:"tokens_before"`
	TokensAfter  int `json:"tokens_after"`
	// Budget and Threshold are the context window and the trigger the
	// artifact was applied under.
	Budget    int `json:"budget"`
	Threshold int `json:"threshold"`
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
	// TaskID and LineageID are the optional identity of the work item the
	// message belongs to. They stay empty when the caller does not know
	// them: the store never invents identity.
	TaskID    string `json:"task_id,omitempty"`
	LineageID string `json:"lineage_id,omitempty"`
	// RequestID identifies the frame that produced the message, so the same
	// turn is never executed twice when a client resends it after a lost
	// answer. It is optional: payloads written before it stay readable.
	RequestID string `json:"request_id,omitempty"`
	// Formal marks a turn written by the formal flow (requirement, plan,
	// decision, result, error). Compaction never replaces it (ADR 0045 D4).
	// It is optional so payloads written before the marker stay readable.
	Formal bool `json:"formal,omitempty"`
	// Compaction is set on the artifact that replaces a range in the replay
	// view. The originals stay stored: the artifact is a reference, not a
	// delete.
	Compaction *CompactionRef `json:"compaction,omitempty"`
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
	if !SupportedChatSchema(m.Schema) {
		return fmt.Errorf("chat message: schema %q is not supported", m.Schema)
	}
	return nil
}

// ChatSession is the durable conversation that belongs to one workspace
// scope: the general thread, or the thread of one task (ADR 0041).
type ChatSession struct {
	Schema       string `json:"schema"`
	ID           string `json:"id"`
	WorkspaceDir string `json:"workspace_dir"`
	// TaskID and LineageID are the optional identity of the work item the
	// conversation belongs to. They stay empty for the general thread and
	// for sessions written before the identity existed: the store never
	// invents or infers them.
	TaskID    string `json:"task_id,omitempty"`
	LineageID string `json:"lineage_id,omitempty"`
	// ProviderSessionID is the provider-owned handle for this conversation.
	// It is optional so sessions stored before provider handles existed
	// remain readable.
	ProviderSessionID string    `json:"provider_session_id,omitempty"`
	UpdatedAt         time.Time `json:"updated_at"`
	MessageCount      int       `json:"message_count"`

	// ProviderSession is the durable identity of the handle above: owner,
	// provider, model and opening date (ADR 0048 D1). It is additive; a
	// session written before it reads its legacy handle as ownerless.
	ProviderSession *orchestration.ProviderSession `json:"provider_session,omitempty"`

	// ClosedProviderSessions is the bounded ledger of provider sessions this
	// conversation closed (ADR 0048 D5). A closed handle is never resumed;
	// the ledger is additive and survives the clear of the conversation.
	ClosedProviderSessions []orchestration.ProviderSessionTombstone `json:"closed_provider_sessions,omitempty"`
}

// EffectiveProviderSession is the identity stored for the conversation. A
// legacy handle without identity is read as ownerless: a successful turn
// adopts it once (ADR 0048 D3). A handle with a tombstone is closed and is
// never returned: a closed session is not resumable (D5).
func (s *ChatSession) EffectiveProviderSession() *orchestration.ProviderSession {
	if s == nil {
		return nil
	}
	owner := orchestration.SessionOwner{Kind: orchestration.SessionOwnerChat, ID: s.ID}
	if s.ProviderSession != nil {
		if orchestration.ProviderSessionTombstoned(s.ClosedProviderSessions, owner, s.ProviderSession.ID) {
			return nil
		}
		return s.ProviderSession
	}
	if s.ProviderSessionID == "" ||
		orchestration.ProviderSessionTombstoned(s.ClosedProviderSessions, owner, s.ProviderSessionID) {
		return nil
	}
	return &orchestration.ProviderSession{ID: s.ProviderSessionID}
}

// CloseProviderSession retires the active provider session of the
// conversation: it appends a tombstone and removes the handle. It reports
// whether a new tombstone was recorded; closing twice is a no-op (ADR 0048
// D5). A conversation without a handle closes nothing.
func (s *ChatSession) CloseProviderSession(cause orchestration.SessionCloseCause, at time.Time) bool {
	if s == nil {
		return false
	}
	active := s.EffectiveProviderSession()
	id := strings.TrimSpace(s.ProviderSessionID)
	if s.ProviderSession != nil && s.ProviderSession.ID != "" {
		id = s.ProviderSession.ID
	}
	if id == "" {
		return false
	}
	owner := orchestration.SessionOwner{Kind: orchestration.SessionOwnerChat, ID: s.ID}
	ledger, closed := orchestration.AppendProviderSessionTombstone(s.ClosedProviderSessions,
		orchestration.NewProviderSessionTombstone(owner, id, active, cause, at))
	s.ClosedProviderSessions = ledger
	s.ProviderSession = nil
	s.ProviderSessionID = ""
	return closed
}

// Validate enforces the invariants for a ChatSession.
func (s *ChatSession) Validate() error {
	if strings.TrimSpace(s.ID) == "" {
		return fmt.Errorf("chat session: id is required")
	}
	if strings.TrimSpace(s.WorkspaceDir) == "" {
		return fmt.Errorf("chat session: workspace dir is required")
	}
	if !SupportedChatSchema(s.Schema) {
		return fmt.Errorf("chat session: schema %q is not supported", s.Schema)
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
