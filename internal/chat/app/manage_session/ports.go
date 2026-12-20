package manage_session

import (
	"context"

	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// SessionRepository defines the storage operations required for session lifecycle management.
type SessionRepository interface {
	// EnsureSession creates the ChatSession if it does not exist yet, or
	// touches its UpdatedAt if it does.
	EnsureSession(ctx context.Context, sess *chat.ChatSession) error

	// GetSession returns the ChatSession with the given ID, or (nil, nil) if no such session exists.
	GetSession(ctx context.Context, sessionID string) (*chat.ChatSession, error)

	// ListSessions returns all existing chat sessions.
	ListSessions(ctx context.Context) ([]chat.ChatSession, error)

	// DeleteSession closes the provider session of the conversation and
	// removes the chat session and all its associated messages. It returns
	// the tombstone recorded for the provider session, or nil when there was
	// none (ADR 0048 D6).
	DeleteSession(ctx context.Context, sessionID string) (*orchestration.ProviderSessionTombstone, error)

	// ClearSession removes every message associated with sessionID and
	// closes its provider session. Other sessions remain untouched.
	// ClearSession is idempotent: a second call is a no-op.
	ClearSession(ctx context.Context, sessionID string) error

	// GetProviderSessionID returns the provider-owned session handle stored for the chat session.
	GetProviderSessionID(ctx context.Context, sessionID string) (string, error)

	// SetProviderSessionID stores the provider-owned session handle for the chat session.
	SetProviderSessionID(ctx context.Context, sessionID, providerSessionID string) error
}
