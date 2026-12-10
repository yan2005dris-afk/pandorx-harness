package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	chatsqlite "github.com/yan2005dris-afk/pandorx/internal/chat/adapters/sqlite"
	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
)

func newTestRepo(t *testing.T) *chatsqlite.ChatRepositorySQLite {
	t.Helper()
	dir := t.TempDir()
	sink, err := orchsqlite.Open(filepath.Join(dir, "pandorx.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sink.Close() })
	return chatsqlite.NewChatRepositorySQLite(sink.DB())
}

func TestChatRepositorySQLite_SessionsAndMessages(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	sess := &chat.ChatSession{
		ID:           "s_test_1",
		WorkspaceDir: "/tmp/ws1",
	}
	if err := repo.EnsureSession(ctx, sess); err != nil {
		t.Fatalf("EnsureSession: %v", err)
	}

	gotSess, err := repo.GetSession(ctx, "s_test_1")
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if gotSess == nil || gotSess.WorkspaceDir != "/tmp/ws1" {
		t.Fatalf("unexpected session: %+v", gotSess)
	}

	if err := repo.SetProviderSessionID(ctx, "s_test_1", "prov_1"); err != nil {
		t.Fatalf("SetProviderSessionID: %v", err)
	}
	pID, err := repo.GetProviderSessionID(ctx, "s_test_1")
	if err != nil {
		t.Fatalf("GetProviderSessionID: %v", err)
	}
	if pID != "prov_1" {
		t.Fatalf("got provider session ID %q, want prov_1", pID)
	}

	msg := &chat.ChatMessage{
		ID:        "msg_1",
		SessionID: "s_test_1",
		Role:      chat.ChatRoleUser,
		Content:   "hello",
		CreatedAt: time.Now().UTC(),
	}
	if err := repo.SaveMessage(ctx, msg); err != nil {
		t.Fatalf("SaveMessage: %v", err)
	}

	msgs, err := repo.ListMessages(ctx, "s_test_1", 10)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if len(msgs) != 1 || msgs[0].Content != "hello" {
		t.Fatalf("unexpected messages: %+v", msgs)
	}

	sessions, err := repo.ListSessions(ctx)
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessions))
	}

	if err := repo.ClearSession(ctx, "s_test_1"); err != nil {
		t.Fatalf("ClearSession: %v", err)
	}
	msgs, err = repo.ListMessages(ctx, "s_test_1", 10)
	if err != nil {
		t.Fatalf("ListMessages after clear: %v", err)
	}
	if len(msgs) != 0 {
		t.Fatalf("expected 0 messages after clear, got %d", len(msgs))
	}

	if err := repo.DeleteSession(ctx, "s_test_1"); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	gotSess, err = repo.GetSession(ctx, "s_test_1")
	if err != nil {
		t.Fatalf("GetSession after delete: %v", err)
	}
	if gotSess != nil {
		t.Fatalf("expected nil session after delete, got %+v", gotSess)
	}
}
