package sqlite_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	chatsqlite "github.com/yan2005dris-afk/pandorx/internal/chat/adapters/sqlite"
	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func newTestRepo(t *testing.T) (*chatsqlite.ChatRepositorySQLite, *platsqlite.DB) {
	t.Helper()
	dir := t.TempDir()
	sink, err := orchsqlite.Open(filepath.Join(dir, "pandorx.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sink.Close() })
	return chatsqlite.NewChatRepositorySQLite(sink.DB()), sink.DB()
}

func mustSaveMessage(t *testing.T, repo *chatsqlite.ChatRepositorySQLite, msg *chat.ChatMessage) {
	t.Helper()
	if err := repo.SaveMessage(context.Background(), msg); err != nil {
		t.Fatalf("SaveMessage(%s): %v", msg.ID, err)
	}
}

func messageIDs(msgs []chat.ChatMessage) []string {
	ids := make([]string, len(msgs))
	for i, msg := range msgs {
		ids[i] = msg.ID
	}
	return ids
}

func TestChatRepositorySQLite_SessionsAndMessages(t *testing.T) {
	repo, _ := newTestRepo(t)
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

// TestChatRepositorySQLite_ReadsLegacyPayloads keeps a conversation written by
// an older build readable: v1 and unversioned payloads, no identity columns,
// and a stored count. The legacy session keeps accepting new turns and the new
// payload is written with the current schema.
func TestChatRepositorySQLite_ReadsLegacyPayloads(t *testing.T) {
	repo, db := newTestRepo(t)
	ctx := context.Background()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	sessionPayload := `{"schema":"pandorx.chat/v1","id":"cs_legacy","workspace_dir":"/tmp/legacy","updated_at":"2026-01-02T03:04:05Z","message_count":2}`
	v1Message := `{"schema":"pandorx.chat/v1","id":"cm_legacy_v1","session_id":"cs_legacy","role":"user","content":"old turn","created_at":"2026-01-02T03:04:05Z"}`
	unversionedMessage := `{"id":"cm_legacy_raw","session_id":"cs_legacy","role":"assistant","content":"older turn","created_at":"2026-01-02T03:04:04Z"}`
	if _, err := db.Exec(`INSERT INTO chat_sessions (id, payload, updated_at) VALUES (?, ?, ?)`, "cs_legacy", sessionPayload, at); err != nil {
		t.Fatal(err)
	}
	for id, payload := range map[string]string{"cm_legacy_v1": v1Message, "cm_legacy_raw": unversionedMessage} {
		if _, err := db.Exec(`INSERT INTO chat_messages (session_id, id, created_at, payload) VALUES (?, ?, ?, ?)`, "cs_legacy", id, at, payload); err != nil {
			t.Fatal(err)
		}
	}

	sess, err := repo.GetSession(ctx, "cs_legacy")
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if sess == nil || sess.WorkspaceDir != "/tmp/legacy" || sess.MessageCount != 2 {
		t.Fatalf("legacy session = %+v", sess)
	}
	msgs, err := repo.ListMessages(ctx, "cs_legacy", 10)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("legacy messages = %+v", msgs)
	}

	mustSaveMessage(t, repo, &chat.ChatMessage{
		ID: "cm_new", SessionID: "cs_legacy", Role: chat.ChatRoleAssistant,
		Content: "new turn", CreatedAt: at.Add(time.Minute),
	})
	msgs, err = repo.ListMessages(ctx, "cs_legacy", 0)
	if err != nil {
		t.Fatalf("ListMessages after save: %v", err)
	}
	if len(msgs) != 3 {
		t.Fatalf("messages after save = %d, want 3", len(msgs))
	}
	sess, err = repo.GetSession(ctx, "cs_legacy")
	if err != nil {
		t.Fatalf("GetSession after save: %v", err)
	}
	if sess.MessageCount != 3 {
		t.Fatalf("message count = %d, want 3", sess.MessageCount)
	}

	var raw string
	if err := db.QueryRow(`SELECT payload FROM chat_messages WHERE id = 'cm_new'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var stored chat.ChatMessage
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Schema != chat.ChatSchema {
		t.Fatalf("stored schema = %q, want %q", stored.Schema, chat.ChatSchema)
	}
}

func TestChatRepositorySQLite_ListMessagesStableOrderAndLimit(t *testing.T) {
	repo, _ := newTestRepo(t)
	ctx := context.Background()
	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "s_order", WorkspaceDir: "/tmp/ws"}); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	for _, entry := range []struct {
		id string
		at time.Time
	}{
		{"cm_c", base},
		{"cm_a", base},
		{"cm_b", base},
		{"cm_early", base.Add(-time.Hour)},
		{"cm_late", base.Add(time.Hour)},
	} {
		mustSaveMessage(t, repo, &chat.ChatMessage{
			ID: entry.id, SessionID: "s_order", Role: chat.ChatRoleUser,
			Content: entry.id, CreatedAt: entry.at,
		})
	}

	all, err := repo.ListMessages(ctx, "s_order", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := messageIDs(all), []string{"cm_early", "cm_a", "cm_b", "cm_c", "cm_late"}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}

	// Ties on created_at keep the same order on every call, and a limit
	// keeps the newest messages.
	for i := 0; i < 3; i++ {
		limited, err := repo.ListMessages(ctx, "s_order", 2)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := messageIDs(limited), []string{"cm_c", "cm_late"}; !slices.Equal(got, want) {
			t.Fatalf("limited order = %v, want %v", got, want)
		}
	}
	over, err := repo.ListMessages(ctx, "s_order", 99)
	if err != nil {
		t.Fatal(err)
	}
	if len(over) != 5 {
		t.Fatalf("limit above count returned %d messages, want 5", len(over))
	}
}

func TestChatRepositorySQLite_MessageCountCountsOnlyNewMessages(t *testing.T) {
	repo, _ := newTestRepo(t)
	ctx := context.Background()
	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "s_count", WorkspaceDir: "/tmp/ws"}); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		t.Helper()
		sess, err := repo.GetSession(ctx, "s_count")
		if err != nil {
			t.Fatal(err)
		}
		return sess.MessageCount
	}

	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	msg := &chat.ChatMessage{ID: "cm_1", SessionID: "s_count", Role: chat.ChatRoleUser, Content: "one", CreatedAt: at}
	mustSaveMessage(t, repo, msg)
	if got := count(); got != 1 {
		t.Fatalf("count after first save = %d, want 1", got)
	}

	msg.Content = "one edited"
	mustSaveMessage(t, repo, msg)
	if got := count(); got != 1 {
		t.Fatalf("count after re-save = %d, want 1", got)
	}

	mustSaveMessage(t, repo, &chat.ChatMessage{
		ID: "cm_2", SessionID: "s_count", Role: chat.ChatRoleAssistant,
		Content: "two", CreatedAt: at.Add(time.Second),
	})
	if got := count(); got != 2 {
		t.Fatalf("count after second message = %d, want 2", got)
	}

	if err := repo.ClearSession(ctx, "s_count"); err != nil {
		t.Fatal(err)
	}
	if got := count(); got != 0 {
		t.Fatalf("count after clear = %d, want 0", got)
	}
}

func TestChatRepositorySQLite_SaveMessageRequiresSession(t *testing.T) {
	repo, _ := newTestRepo(t)
	ctx := context.Background()
	msg := &chat.ChatMessage{
		ID: "cm_orphan", SessionID: "cs_missing", Role: chat.ChatRoleUser,
		Content: "orphan", CreatedAt: time.Now().UTC(),
	}
	err := repo.SaveMessage(ctx, msg)
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("SaveMessage without session error = %v, want a missing-session error", err)
	}
	sess, err := repo.GetSession(ctx, "cs_missing")
	if err != nil {
		t.Fatal(err)
	}
	if sess != nil {
		t.Fatalf("SaveMessage created a session: %+v", sess)
	}

	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "cs_missing", WorkspaceDir: "/tmp/ws"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveMessage(ctx, msg); err != nil {
		t.Fatalf("SaveMessage after EnsureSession: %v", err)
	}
}

func TestChatRepositorySQLite_RejectsUnknownPayloadSchema(t *testing.T) {
	repo, db := newTestRepo(t)
	ctx := context.Background()
	at := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)

	if _, err := db.Exec(`INSERT INTO chat_sessions (id, payload, updated_at) VALUES (?, ?, ?)`,
		"cs_bad", `{"schema":"pandorx.chat/v99","id":"cs_bad","workspace_dir":"/tmp/ws","updated_at":"2026-04-05T06:07:08Z","message_count":0}`, at); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetSession(ctx, "cs_bad"); err == nil || !strings.Contains(err.Error(), "schema") {
		t.Fatalf("GetSession unknown schema error = %v", err)
	}

	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "cs_ok", WorkspaceDir: "/tmp/ws"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO chat_messages (session_id, id, created_at, payload) VALUES (?, ?, ?, ?)`,
		"cs_ok", "cm_bad", at, `{"schema":"pandorx.chat/v99","id":"cm_bad","session_id":"cs_ok","role":"user","content":"x","created_at":"2026-04-05T06:07:08Z"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ListMessages(ctx, "cs_ok", 0); err == nil || !strings.Contains(err.Error(), "schema") {
		t.Fatalf("ListMessages unknown schema error = %v", err)
	}

	err := repo.SaveMessage(ctx, &chat.ChatMessage{
		Schema: "pandorx.chat/v99", ID: "cm_new", SessionID: "cs_ok",
		Role: chat.ChatRoleUser, Content: "x", CreatedAt: at,
	})
	if err == nil || !strings.Contains(err.Error(), "schema") {
		t.Fatalf("SaveMessage unknown schema error = %v", err)
	}
}

func TestChatRepositorySQLite_PersistsMessageIdentity(t *testing.T) {
	repo, _ := newTestRepo(t)
	ctx := context.Background()
	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "s_identity", WorkspaceDir: "/tmp/ws"}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	mustSaveMessage(t, repo, &chat.ChatMessage{
		ID: "cm_identified", SessionID: "s_identity", Role: chat.ChatRoleAssistant,
		Content: "with identity", TaskID: "task-1", LineageID: "lin-1", CreatedAt: at,
	})
	mustSaveMessage(t, repo, &chat.ChatMessage{
		ID: "cm_plain", SessionID: "s_identity", Role: chat.ChatRoleUser,
		Content: "without identity", CreatedAt: at.Add(time.Second),
	})

	msgs, err := repo.ListMessages(ctx, "s_identity", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("len = %d, want 2", len(msgs))
	}
	if msgs[0].TaskID != "task-1" || msgs[0].LineageID != "lin-1" {
		t.Fatalf("identity = %q/%q, want task-1/lin-1", msgs[0].TaskID, msgs[0].LineageID)
	}
	if msgs[1].TaskID != "" || msgs[1].LineageID != "" {
		t.Fatalf("invented identity = %q/%q", msgs[1].TaskID, msgs[1].LineageID)
	}
}
