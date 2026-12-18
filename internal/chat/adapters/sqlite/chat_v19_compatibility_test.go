package sqlite_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	chatsqlite "github.com/yan2005dris-afk/pandorx/internal/chat/adapters/sqlite"
	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// seedV19Workspace applies the committed v19 chat fixture to a temporary
// database and returns its path. The fixture is the historical shape, so the
// current binary is the one that migrates it.
func seedV19Workspace(t *testing.T) string {
	t.Helper()
	seed, err := os.ReadFile(filepath.Join("testdata", "workspace_v19_chat.sql"))
	if err != nil {
		t.Fatalf("read v19 fixture: %v", err)
	}
	path := filepath.Join(t.TempDir(), "pandorx.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open fixture database: %v", err)
	}
	if _, err := raw.Exec(string(seed)); err != nil {
		_ = raw.Close()
		t.Fatalf("apply v19 fixture: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close fixture database: %v", err)
	}
	return path
}

// TestV19WorkspaceChatCompatibility opens a real v19 workspace fixture with the
// current binary: the sequence migration preserves the old order and every
// payload, existing sessions still read and accept turns, and a new task
// conversation neither collides with nor rewrites the legacy thread
// (ADR 0041 D2/D6, A37 WU4).
func TestV19WorkspaceChatCompatibility(t *testing.T) {
	path := seedV19Workspace(t)

	// The fixture must really be v19 without seq; a current-schema database
	// would make this test prove nothing about migrating a previous one.
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("reopen fixture: %v", err)
	}
	var version, hasSeq int
	if err := raw.QueryRow(`SELECT version FROM schema_migrations WHERE scope = 'workspace'`).Scan(&version); err != nil {
		t.Fatalf("read fixture version: %v", err)
	}
	if err := raw.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('chat_messages') WHERE name = 'seq'`).Scan(&hasSeq); err != nil {
		t.Fatalf("inspect fixture sequence column: %v", err)
	}
	_ = raw.Close()
	if version != 19 || hasSeq != 0 {
		t.Fatalf("fixture is not a v19 workspace: version=%d seq columns=%d", version, hasSeq)
	}

	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatalf("open and migrate v19 fixture: %v", err)
	}
	defer db.Close()
	ctx := context.Background()
	if got, err := db.SchemaVersion(ctx, platsqlite.ScopeWorkspace); err != nil || got != platsqlite.WorkspaceSchemaVersion() {
		t.Fatalf("migrated version = %d (err %v), want %d", got, err, platsqlite.WorkspaceSchemaVersion())
	}

	repo := chatsqlite.NewChatRepositorySQLite(db)
	session, err := repo.GetSession(ctx, "cs_legacy")
	if err != nil || session == nil {
		t.Fatalf("GetSession(cs_legacy) = %+v, %v", session, err)
	}
	if session.WorkspaceDir != "/tmp/a37-workspace" || session.ProviderSessionID != "prov-legacy" || session.MessageCount != 3 {
		t.Fatalf("legacy session changed: %+v", session)
	}

	wantIDs := []string{"cm_v1", "cm_v2", "cm_unversioned"}
	messages, err := repo.ListMessages(ctx, "cs_legacy", 0)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if got := messageIDs(messages); len(got) != len(wantIDs) || got[0] != wantIDs[0] || got[1] != wantIDs[1] || got[2] != wantIDs[2] {
		t.Fatalf("legacy order = %v, want %v", got, wantIDs)
	}
	if messages[0].Schema != chat.ChatSchemaV1 || messages[0].Content != "first turn" {
		t.Fatalf("v1 payload changed: %+v", messages[0])
	}
	if messages[1].Schema != chat.ChatSchemaV2 || messages[1].TaskID != "a37-task" || messages[1].LineageID != "lin-a37" {
		t.Fatalf("v2 identity changed: %+v", messages[1])
	}
	if messages[2].Schema != "" || messages[2].Content != "legacy turn" {
		t.Fatalf("unversioned payload changed: %+v", messages[2])
	}

	// The backfill ranked the history by the order the old reader used.
	sequenced := queryInts(t, db, `SELECT seq FROM chat_messages WHERE session_id = 'cs_legacy' ORDER BY seq`)
	if len(sequenced) != 3 || sequenced[0] != 1 || sequenced[1] != 2 || sequenced[2] != 3 {
		t.Fatalf("backfilled sequences = %v, want 1..3", sequenced)
	}

	// Opening does not rewrite the task pointer the approval projection wrote.
	var chatSessionID, lineageID string
	if err := db.QueryRow(`SELECT chat_session_id, lineage_id FROM tasks WHERE slug = 'a37-task'`).Scan(&chatSessionID, &lineageID); err != nil {
		t.Fatalf("read task pointers: %v", err)
	}
	if chatSessionID != "cs_legacy" || lineageID != "lin-a37" {
		t.Fatalf("task pointers = (%q, %q), want (cs_legacy, lin-a37)", chatSessionID, lineageID)
	}

	// A task conversation derives its own id: it must not collide with the
	// general thread, and writing to it must leave the thread untouched.
	taskSessionID := chat.ConversationID("/tmp/a37-workspace", chat.TaskScope("a37-task"))
	if taskSessionID == "cs_legacy" {
		t.Fatalf("task conversation collides with the general thread: %s", taskSessionID)
	}
	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: taskSessionID, WorkspaceDir: "/tmp/a37-workspace", TaskID: "a37-task"}); err != nil {
		t.Fatalf("EnsureSession(task): %v", err)
	}
	mustSaveMessage(t, repo, &chat.ChatMessage{
		ID: "cm_task", SessionID: taskSessionID, Role: chat.ChatRoleUser,
		Content: "task turn", TaskID: "a37-task",
		CreatedAt: time.Date(2026, 1, 2, 5, 0, 0, 0, time.UTC),
	})
	if seq := queryInts(t, db, `SELECT seq FROM chat_messages WHERE session_id = '`+taskSessionID+`'`); len(seq) != 1 || seq[0] != 1 {
		t.Fatalf("task conversation sequences = %v, want [1]", seq)
	}
	general, err := repo.ListMessages(ctx, "cs_legacy", 0)
	if err != nil || len(general) != 3 {
		t.Fatalf("general thread after task write = %d messages (err %v), want 3", len(general), err)
	}
	session, err = repo.GetSession(ctx, "cs_legacy")
	if err != nil || session.MessageCount != 3 {
		t.Fatalf("general session after task write = %+v (err %v), want 3 messages", session, err)
	}
}
