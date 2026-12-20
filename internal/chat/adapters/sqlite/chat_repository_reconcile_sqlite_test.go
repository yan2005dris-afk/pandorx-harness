package sqlite_test

import (
	"context"
	"testing"
	"time"

	chatsqlite "github.com/yan2005dris-afk/pandorx/internal/chat/adapters/sqlite"
	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// TestListProviderSessionOwners proves the chat side of reconciliation: only
// effective handles are owners, a closed handle is not one, and a conversation
// that only survives as messages is reported with no handle.
func TestListProviderSessionOwners(t *testing.T) {
	repo, db := newTestRepo(t)
	ctx := context.Background()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	for _, id := range []string{"cs_live", "cs_empty", "cs_closed"} {
		if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: id, WorkspaceDir: "/w"}); err != nil {
			t.Fatal(err)
		}
	}
	mustSaveMessage(t, repo, &chat.ChatMessage{ID: "cm_1", SessionID: "cs_live", Role: chat.ChatRoleUser, Content: "hello", CreatedAt: at})
	if err := repo.SetProviderSessionID(ctx, "cs_live", "prov-live"); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetProviderSessionID(ctx, "cs_empty", "prov-empty"); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetProviderSessionID(ctx, "cs_closed", "prov-closed"); err != nil {
		t.Fatal(err)
	}
	if err := repo.CloseProviderSession(ctx, "cs_closed", orchestration.SessionCloseRequested); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO chat_messages (session_id, id, created_at, payload) VALUES ('cs_gone', 'cm_gone', ?, '{}')`, at); err != nil {
		t.Fatal(err)
	}

	owners, err := repo.ListProviderSessionOwners(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]chatsqlite.ProviderSessionOwner{}
	for _, owner := range owners {
		byID[owner.SessionID] = chatsqlite.ProviderSessionOwner{SessionID: owner.SessionID, Session: owner.Session, Messages: owner.Messages, OwnerExists: owner.OwnerExists}
	}
	if got := byID["cs_live"]; got.Session == nil || got.Session.ID != "prov-live" || got.Messages != 1 || !got.OwnerExists {
		t.Errorf("cs_live = %+v, want its live handle and one message", got)
	}
	if got := byID["cs_empty"]; got.Session == nil || got.Session.ID != "prov-empty" || got.Messages != 0 {
		t.Errorf("cs_empty = %+v, want the handle with no message", got)
	}
	if _, found := byID["cs_closed"]; found {
		t.Error("a closed handle is not an effective owner")
	}
	if got := byID["cs_gone"]; got.OwnerExists || got.Session != nil || got.Messages != 1 {
		t.Errorf("cs_gone = %+v, want the absent conversation with its message count", got)
	}
}
