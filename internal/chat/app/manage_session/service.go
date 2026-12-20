package manage_session

import (
	"context"
	"fmt"
	"time"

	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
)

// Service provides session lifecycle and management operations.
type Service struct {
	repo SessionRepository
}

// NewService wires the manage_session application service to its persistence port.
func NewService(repo SessionRepository) *Service {
	return &Service{repo: repo}
}

// CreateSession initializes a new ChatSession for the specified workspace.
func (s *Service) CreateSession(ctx context.Context, workspaceDir string) (*chat.ChatSession, error) {
	if workspaceDir == "" {
		return nil, fmt.Errorf("chat manage_session: workspace dir is required")
	}
	id, err := chat.NewChatSessionID()
	if err != nil {
		return nil, fmt.Errorf("chat manage_session: generate session id: %w", err)
	}
	sess := &chat.ChatSession{
		Schema:       chat.ChatSchema,
		ID:           id,
		WorkspaceDir: workspaceDir,
		UpdatedAt:    time.Now().UTC(),
		MessageCount: 0,
	}
	if err := s.repo.EnsureSession(ctx, sess); err != nil {
		return nil, fmt.Errorf("chat manage_session: create session: %w", err)
	}
	return sess, nil
}

// EnsureSession guarantees that the given session exists or updates its touch timestamp.
func (s *Service) EnsureSession(ctx context.Context, sess *chat.ChatSession) error {
	if sess == nil {
		return fmt.Errorf("chat manage_session: session is nil")
	}
	return s.repo.EnsureSession(ctx, sess)
}

// GetSession retrieves the chat session with the given ID.
func (s *Service) GetSession(ctx context.Context, sessionID string) (*chat.ChatSession, error) {
	if sessionID == "" {
		return nil, fmt.Errorf("chat manage_session: sessionID is required")
	}
	return s.repo.GetSession(ctx, sessionID)
}

// ListSessions returns all existing sessions.
func (s *Service) ListSessions(ctx context.Context) ([]chat.ChatSession, error) {
	return s.repo.ListSessions(ctx)
}

// DeleteSession deletes a session by ID. The provider session of the
// conversation is closed first and the closure is reported by the repository
// (ADR 0048 D6).
func (s *Service) DeleteSession(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return fmt.Errorf("chat manage_session: sessionID is required")
	}
	_, err := s.repo.DeleteSession(ctx, sessionID)
	return err
}

// ClearSession removes every message associated with the session and closes
// its provider session: the handle never survives the clear (ADR 0048 D5-D6).
func (s *Service) ClearSession(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return fmt.Errorf("chat manage_session: sessionID is required")
	}
	return s.repo.ClearSession(ctx, sessionID)
}

// GetProviderSessionID retrieves the provider handle for the session.
func (s *Service) GetProviderSessionID(ctx context.Context, sessionID string) (string, error) {
	if sessionID == "" {
		return "", fmt.Errorf("chat manage_session: sessionID is required")
	}
	return s.repo.GetProviderSessionID(ctx, sessionID)
}

// SetProviderSessionID stores the provider handle for the session.
func (s *Service) SetProviderSessionID(ctx context.Context, sessionID, providerSessionID string) error {
	if sessionID == "" {
		return fmt.Errorf("chat manage_session: sessionID is required")
	}
	return s.repo.SetProviderSessionID(ctx, sessionID, providerSessionID)
}
