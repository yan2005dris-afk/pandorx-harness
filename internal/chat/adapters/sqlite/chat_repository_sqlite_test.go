package sqlite_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	chatsqlite "github.com/yan2005dris-afk/pandorx/internal/chat/adapters/sqlite"
	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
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

// queryInts runs a single-column integer query, used to inspect the stored
// sequence, which is a column and not part of the message payload.
func queryInts(t *testing.T, db *platsqlite.DB, query string) []int64 {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var value int64
		if err := rows.Scan(&value); err != nil {
			t.Fatalf("scan %q: %v", query, err)
		}
		out = append(out, value)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate %q: %v", query, err)
	}
	return out
}

func TestChatRepositorySQLite_ProviderSessionIdentity(t *testing.T) {
	repo, _ := newTestRepo(t)
	ctx := context.Background()
	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "s_identity", WorkspaceDir: "/tmp/ws"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetProviderSessionID(ctx, "s_identity", "legacy-1"); err != nil {
		t.Fatal(err)
	}
	legacy, err := repo.GetProviderSession(ctx, "s_identity")
	if err != nil {
		t.Fatal(err)
	}
	if legacy == nil || legacy.ID != "legacy-1" || legacy.HasOwner() {
		t.Fatalf("legacy identity = %+v, want an ownerless handle", legacy)
	}

	stored := &orchestration.ProviderSession{
		ID: "legacy-1", Provider: "claude", Model: "opus",
		OwnerKind: orchestration.SessionOwnerChat, OwnerID: "s_identity",
		OpenedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}
	if err := repo.SetProviderSession(ctx, "s_identity", stored); err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetProviderSession(ctx, "s_identity")
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || !got.OwnedBy(stored.Owner()) || got.Provider != "claude" || !got.OpenedAt.Equal(stored.OpenedAt) {
		t.Fatalf("stored identity = %+v, want %+v", got, stored)
	}
	if id, err := repo.GetProviderSessionID(ctx, "s_identity"); err != nil || id != "legacy-1" {
		t.Fatalf("legacy string = %q, %v; want it kept in sync", id, err)
	}
}

// TestChatRepositorySQLite_ClearAndDeleteCloseTheProviderSession pins ADR
// 0048 D5-D6: clearing retires the handle with exactly one tombstone (a second
// clear is a no-op and a closed handle is never effective again), and deleting
// closes the session and reports its tombstone before the row is gone.
func TestChatRepositorySQLite_ClearAndDeleteCloseTheProviderSession(t *testing.T) {
	repo, _ := newTestRepo(t)
	ctx := context.Background()
	stored := func(owner string) *orchestration.ProviderSession {
		return &orchestration.ProviderSession{
			ID: "provider-" + owner, Provider: "claude", Model: "opus",
			OwnerKind: orchestration.SessionOwnerChat, OwnerID: owner,
			OpenedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		}
	}
	for _, id := range []string{"cs_clear", "cs_delete"} {
		if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: id, WorkspaceDir: "/tmp/ws"}); err != nil {
			t.Fatal(err)
		}
		if err := repo.SetProviderSession(ctx, id, stored(id)); err != nil {
			t.Fatal(err)
		}
	}

	if err := repo.ClearSession(ctx, "cs_clear"); err != nil {
		t.Fatal(err)
	}
	sess, err := repo.GetSession(ctx, "cs_clear")
	if err != nil {
		t.Fatal(err)
	}
	if sess.ProviderSessionID != "" || sess.ProviderSession != nil || sess.EffectiveProviderSession() != nil {
		t.Fatalf("session = (%q, %+v), want the handle removed and not effective", sess.ProviderSessionID, sess.ProviderSession)
	}
	if len(sess.ClosedProviderSessions) != 1 {
		t.Fatalf("tombstones = %+v, want exactly one", sess.ClosedProviderSessions)
	}
	if tomb := sess.ClosedProviderSessions[0]; tomb.ID != "provider-cs_clear" || tomb.Cause != orchestration.SessionCloseCleared || tomb.Provider != "claude" {
		t.Fatalf("tombstone = %+v, want provider-cs_clear closed by clear", tomb)
	}

	// Clearing twice does not duplicate the tombstone, and writing the
	// handle back does not revive it: the tombstone wins.
	if err := repo.ClearSession(ctx, "cs_clear"); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetProviderSession(ctx, "cs_clear", stored("cs_clear")); err != nil {
		t.Fatal(err)
	}
	if sess, err := repo.GetSession(ctx, "cs_clear"); err != nil || len(sess.ClosedProviderSessions) != 1 || sess.EffectiveProviderSession() != nil {
		t.Fatalf("after a second clear = %+v, %v; want one tombstone and no effective session", sess, err)
	}

	tomb, err := repo.DeleteSession(ctx, "cs_delete")
	if err != nil {
		t.Fatal(err)
	}
	if tomb == nil || tomb.ID != "provider-cs_delete" || tomb.Cause != orchestration.SessionCloseDeleted {
		t.Fatalf("tombstone = %+v, want provider-cs_delete closed by delete", tomb)
	}
	if sess, err := repo.GetSession(ctx, "cs_delete"); err != nil || sess != nil {
		t.Fatalf("session after delete = %+v, %v; want none", sess, err)
	}
	// Deleting a conversation that does not exist closes nothing and fails
	// nothing.
	if tomb, err := repo.DeleteSession(ctx, "cs_delete"); err != nil || tomb != nil {
		t.Fatalf("second delete = %+v, %v; want a no-op", tomb, err)
	}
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

	if _, err := repo.DeleteSession(ctx, "s_test_1"); err != nil {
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

// TestChatRepositorySQLite_SequenceOrdersEqualTimestamps proves the stored
// sequence, not the random id or the caller's clock, defines the conversation
// order (ADR 0041 D4).
func TestChatRepositorySQLite_SequenceOrdersEqualTimestamps(t *testing.T) {
	repo, _ := newTestRepo(t)
	ctx := context.Background()
	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "s_order", WorkspaceDir: "/tmp/ws"}); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	// Every turn shares a timestamp and the ids sort against insertion order:
	// only the sequence can preserve the conversation.
	for _, id := range []string{"cm_c", "cm_a", "cm_b"} {
		mustSaveMessage(t, repo, &chat.ChatMessage{
			ID: id, SessionID: "s_order", Role: chat.ChatRoleUser, Content: id, CreatedAt: base,
		})
	}
	mustSaveMessage(t, repo, &chat.ChatMessage{
		ID: "cm_early", SessionID: "s_order", Role: chat.ChatRoleUser,
		Content: "early", CreatedAt: base.Add(-time.Hour),
	})
	mustSaveMessage(t, repo, &chat.ChatMessage{
		ID: "cm_late", SessionID: "s_order", Role: chat.ChatRoleAssistant,
		Content: "late", CreatedAt: base.Add(time.Hour),
	})

	want := []string{"cm_c", "cm_a", "cm_b", "cm_early", "cm_late"}
	all, err := repo.ListMessages(ctx, "s_order", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := messageIDs(all); !slices.Equal(got, want) {
		t.Fatalf("order = %v, want insertion order %v", got, want)
	}

	// Re-saving a turn keeps its sequence even when the caller moves its
	// timestamp: an edit never reorders the conversation.
	resaved := all[0]
	resaved.CreatedAt = base.Add(24 * time.Hour)
	resaved.Content = "edited"
	mustSaveMessage(t, repo, &resaved)
	all, err = repo.ListMessages(ctx, "s_order", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := messageIDs(all); !slices.Equal(got, want) {
		t.Fatalf("order after re-save = %v, want %v", got, want)
	}

	// A limit keeps the newest turns, returned oldest first.
	limited, err := repo.ListMessages(ctx, "s_order", 2)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := messageIDs(limited), []string{"cm_early", "cm_late"}; !slices.Equal(got, want) {
		t.Fatalf("limited order = %v, want %v", got, want)
	}
	over, err := repo.ListMessages(ctx, "s_order", 99)
	if err != nil {
		t.Fatal(err)
	}
	if len(over) != 5 {
		t.Fatalf("limit above count returned %d messages, want 5", len(over))
	}
}

// TestChatRepositorySQLite_SequenceIsMonotonicAcrossConnections saves turns
// through two database connections at once with one shared timestamp: the
// sequence is assigned under SQLite's write lock, so it never repeats or skips.
func TestChatRepositorySQLite_SequenceIsMonotonicAcrossConnections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pandorx.db")
	open := func() (*chatsqlite.ChatRepositorySQLite, *platsqlite.DB) {
		db, err := platsqlite.Open(path)
		if err != nil {
			t.Fatalf("open workspace: %v", err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return chatsqlite.NewChatRepositorySQLite(db), db
	}
	first, firstDB := open()
	second, _ := open()
	ctx := context.Background()
	if err := first.EnsureSession(ctx, &chat.ChatSession{ID: "s_shared", WorkspaceDir: "/tmp/ws"}); err != nil {
		t.Fatal(err)
	}

	const turns = 12
	repos := []*chatsqlite.ChatRepositorySQLite{first, second}
	at := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, turns)
	for i := 0; i < turns; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			errs[i] = repos[i%len(repos)].SaveMessage(ctx, &chat.ChatMessage{
				ID: fmt.Sprintf("cm_%02d", i), SessionID: "s_shared",
				Role: chat.ChatRoleUser, Content: "turn", CreatedAt: at,
			})
		}(i)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("turn %d: %v", i, err)
		}
	}

	seqs := queryInts(t, firstDB, `SELECT seq FROM chat_messages WHERE session_id = 's_shared' ORDER BY seq`)
	if len(seqs) != turns {
		t.Fatalf("stored sequences = %v, want %d values", seqs, turns)
	}
	for i, seq := range seqs {
		if seq != int64(i+1) {
			t.Fatalf("stored sequences = %v, want 1..%d without gaps or repeats", seqs, turns)
		}
	}
}

// TestChatRepositorySQLite_FallbackOrderForUnsequencedRows keeps rows written
// by a binary older than the sequence readable: the fallback group is ordered
// by (created_at, id) and a limited read never drops it.
func TestChatRepositorySQLite_FallbackOrderForUnsequencedRows(t *testing.T) {
	repo, db := newTestRepo(t)
	ctx := context.Background()
	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "s_fallback", WorkspaceDir: "/tmp/ws"}); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	for _, row := range []struct {
		id string
		at time.Time
	}{
		{"cm_b", base},
		{"cm_a", base},
		{"cm_late", base.Add(time.Hour)},
	} {
		payload := fmt.Sprintf(`{"schema":"pandorx.chat/v2","id":%q,"session_id":"s_fallback","role":"user","content":%q,"created_at":%q}`,
			row.id, row.id, row.at.Format(time.RFC3339))
		if _, err := db.Exec(`INSERT INTO chat_messages (session_id, id, created_at, payload) VALUES (?, ?, ?, ?)`,
			"s_fallback", row.id, row.at, payload); err != nil {
			t.Fatal(err)
		}
	}
	mustSaveMessage(t, repo, &chat.ChatMessage{
		ID: "cm_new", SessionID: "s_fallback", Role: chat.ChatRoleAssistant,
		Content: "new", CreatedAt: base.Add(2 * time.Hour),
	})

	all, err := repo.ListMessages(ctx, "s_fallback", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := messageIDs(all), []string{"cm_new", "cm_a", "cm_b", "cm_late"}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want the sequenced turn then the fallback group %v", got, want)
	}

	limited, err := repo.ListMessages(ctx, "s_fallback", 2)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := messageIDs(limited), []string{"cm_b", "cm_late"}; !slices.Equal(got, want) {
		t.Fatalf("limited order = %v, want the newest fallback rows %v", got, want)
	}
}

// TestChatRepositorySQLite_ReadsEveryPayloadVersion checks that messages
// stored without a schema and with v1, v2, v3 and v4 stay readable.
func TestChatRepositorySQLite_ReadsEveryPayloadVersion(t *testing.T) {
	repo, db := newTestRepo(t)
	ctx := context.Background()
	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "s_versions", WorkspaceDir: "/tmp/ws"}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	versions := []string{"", chat.ChatSchemaV1, chat.ChatSchemaV2, chat.ChatSchemaV3, chat.ChatSchemaV4}
	for i, version := range versions {
		payload := map[string]any{
			"id": fmt.Sprintf("cm_v%d", i), "session_id": "s_versions", "role": "user",
			"content": version, "created_at": at.Add(time.Duration(i) * time.Second),
		}
		if version != "" {
			payload["schema"] = version
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO chat_messages (session_id, id, created_at, payload) VALUES (?, ?, ?, ?)`,
			"s_versions", payload["id"], payload["created_at"], string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	msgs, err := repo.ListMessages(ctx, "s_versions", 0)
	if err != nil {
		t.Fatalf("list every payload version: %v", err)
	}
	if len(msgs) != len(versions) {
		t.Fatalf("read %d messages, want %d", len(msgs), len(versions))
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
		Content: "with identity", TaskID: "task-1", LineageID: "lin-1", Formal: true, CreatedAt: at,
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
	if msgs[0].TaskID != "task-1" || msgs[0].LineageID != "lin-1" || !msgs[0].Formal {
		t.Fatalf("identity = %q/%q formal=%v, want task-1/lin-1 true", msgs[0].TaskID, msgs[0].LineageID, msgs[0].Formal)
	}
	if msgs[1].TaskID != "" || msgs[1].LineageID != "" {
		t.Fatalf("invented identity = %q/%q", msgs[1].TaskID, msgs[1].LineageID)
	}
}
