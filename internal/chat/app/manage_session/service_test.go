package manage_session_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/chat/app/manage_session"
	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

type memorySessionRepo struct {
	sessions map[string]*chat.ChatSession
	cleared  map[string]bool
}

func newMemorySessionRepo() *memorySessionRepo {
	return &memorySessionRepo{
		sessions: make(map[string]*chat.ChatSession),
		cleared:  make(map[string]bool),
	}
}

func (m *memorySessionRepo) EnsureSession(ctx context.Context, sess *chat.ChatSession) error {
	if sess == nil {
		return fmt.Errorf("session is nil")
	}
	if existing, ok := m.sessions[sess.ID]; ok {
		existing.UpdatedAt = time.Now().UTC()
		return nil
	}
	cp := *sess
	m.sessions[sess.ID] = &cp
	return nil
}

func (m *memorySessionRepo) GetSession(ctx context.Context, sessionID string) (*chat.ChatSession, error) {
	s, ok := m.sessions[sessionID]
	if !ok {
		return nil, nil
	}
	cp := *s
	return &cp, nil
}

func (m *memorySessionRepo) ListSessions(ctx context.Context) ([]chat.ChatSession, error) {
	var list []chat.ChatSession
	for _, s := range m.sessions {
		list = append(list, *s)
	}
	return list, nil
}

func (m *memorySessionRepo) DeleteSession(ctx context.Context, sessionID string) (*orchestration.ProviderSessionTombstone, error) {
	delete(m.sessions, sessionID)
	return nil, nil
}

func (m *memorySessionRepo) ClearSession(ctx context.Context, sessionID string) error {
	m.cleared[sessionID] = true
	return nil
}

func (m *memorySessionRepo) GetProviderSessionID(ctx context.Context, sessionID string) (string, error) {
	s, ok := m.sessions[sessionID]
	if !ok {
		return "", nil
	}
	return s.ProviderSessionID, nil
}

func (m *memorySessionRepo) SetProviderSessionID(ctx context.Context, sessionID, providerSessionID string) error {
	s, ok := m.sessions[sessionID]
	if !ok {
		return fmt.Errorf("session not found")
	}
	s.ProviderSessionID = providerSessionID
	return nil
}

func TestManageSessionLifecycle(t *testing.T) {
	repo := newMemorySessionRepo()
	svc := manage_session.NewService(repo)
	ctx := context.Background()

	// CreateSession
	sess, err := svc.CreateSession(ctx, "/path/to/workspace")
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	if sess.ID == "" || sess.WorkspaceDir != "/path/to/workspace" {
		t.Fatalf("unexpected created session: %+v", sess)
	}

	// GetSession
	got, err := svc.GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession failed: %v", err)
	}
	if got == nil || got.ID != sess.ID {
		t.Fatalf("GetSession mismatch: %+v", got)
	}

	// ListSessions
	sessions, err := svc.ListSessions(ctx)
	if err != nil {
		t.Fatalf("ListSessions failed: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessions))
	}

	// ProviderSessionID
	if err := svc.SetProviderSessionID(ctx, sess.ID, "prov-123"); err != nil {
		t.Fatalf("SetProviderSessionID failed: %v", err)
	}
	pID, err := svc.GetProviderSessionID(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetProviderSessionID failed: %v", err)
	}
	if pID != "prov-123" {
		t.Fatalf("expected prov-123, got %q", pID)
	}

	// ClearSession
	if err := svc.ClearSession(ctx, sess.ID); err != nil {
		t.Fatalf("ClearSession failed: %v", err)
	}
	if !repo.cleared[sess.ID] {
		t.Fatalf("expected session to be cleared")
	}

	// DeleteSession
	if err := svc.DeleteSession(ctx, sess.ID); err != nil {
		t.Fatalf("DeleteSession failed: %v", err)
	}
	afterDel, err := svc.GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession after delete failed: %v", err)
	}
	if afterDel != nil {
		t.Fatalf("expected nil after delete, got %+v", afterDel)
	}
}

func TestManageSessionValidations(t *testing.T) {
	repo := newMemorySessionRepo()
	svc := manage_session.NewService(repo)
	ctx := context.Background()

	if _, err := svc.CreateSession(ctx, ""); err == nil {
		t.Fatal("expected error on empty workspaceDir")
	}
	if err := svc.EnsureSession(ctx, nil); err == nil {
		t.Fatal("expected error on nil session")
	}
	if _, err := svc.GetSession(ctx, ""); err == nil {
		t.Fatal("expected error on empty sessionID")
	}
	if err := svc.DeleteSession(ctx, ""); err == nil {
		t.Fatal("expected error on empty sessionID")
	}
	if err := svc.ClearSession(ctx, ""); err == nil {
		t.Fatal("expected error on empty sessionID")
	}
	if _, err := svc.GetProviderSessionID(ctx, ""); err == nil {
		t.Fatal("expected error on empty sessionID")
	}
	if err := svc.SetProviderSessionID(ctx, "", "prov"); err == nil {
		t.Fatal("expected error on empty sessionID")
	}
}
