package main

import (
	"context"
	"crypto/sha256"
	"os"
	"strings"
	"testing"
	"time"

	chatsqlite "github.com/yan2005dris-afk/pandorx/internal/chat/adapters/sqlite"
	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	platformsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// newChatDoctorWorkspace creates a clean git workspace with its SQLite
// database at the current schema for the R8 tests.
func newChatDoctorWorkspace(t *testing.T) (string, *platformsqlite.DB) {
	t.Helper()
	t.Setenv("PANDORX_HOME", t.TempDir())
	root := t.TempDir()
	initPDDTestRepo(t, root)
	path, err := storage.ProjectDBPath(root)
	if err != nil {
		t.Fatal(err)
	}
	db, err := platformsqlite.Open(path, platformsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return root, db
}

// fileHash identifies the database content across one doctor run.
func fileHash(t *testing.T, path string) [32]byte {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return sha256.Sum256(content)
}

// TestPddDoctorReportsChatFindings seeds every R8 finding, runs the doctor and
// proves the report did not write to the workspace database.
func TestPddDoctorReportsChatFindings(t *testing.T) {
	root, db := newChatDoctorWorkspace(t)
	ctx := context.Background()
	repo := chatsqlite.NewChatRepositorySQLite(db)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	// A task conversation whose message carries no task identity.
	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "cs_task", WorkspaceDir: root, TaskID: "task-a"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveMessage(ctx, &chat.ChatMessage{ID: "cm_no_identity", SessionID: "cs_task", Role: chat.ChatRoleUser, Content: "unattributed", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}

	// A provider handle with no persisted message behind it.
	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "cs_handle", WorkspaceDir: root}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetProviderSessionID(ctx, "cs_handle", "prov-orphan"); err != nil {
		t.Fatal(err)
	}

	// An unreadable session, a task pointing at a missing session and a
	// message written without sequence after the v20 migration.
	for _, stmt := range []string{
		`INSERT INTO chat_sessions (id, payload, updated_at) VALUES ('cs_future', '{"schema":"pandorx.chat/v9","id":"cs_future","workspace_dir":"/w"}', '2026-01-02T03:04:05Z')`,
		`INSERT INTO tasks (id, slug, title, chat_session_id, lineage_id, created_at, updated_at) VALUES ('task-ghost', 'ghost-task', 'Ghost', 'cs_missing', 'lin-ghost', '2026-01-02T03:04:05Z', '2026-01-02T03:04:05Z')`,
		`INSERT INTO chat_messages (session_id, id, created_at, payload) VALUES ('cs_task', 'cm_unsequenced', '2026-01-02T03:04:05Z', '{"schema":"pandorx.chat/v2","id":"cm_unsequenced","session_id":"cs_task","role":"user","content":"old binary","created_at":"2026-01-02T03:04:05Z"}')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed %q: %v", stmt, err)
		}
	}

	path, err := storage.ProjectDBPath(root)
	if err != nil {
		t.Fatal(err)
	}
	before := fileHash(t, path)
	out, err := executePDDTestCommand(t, root, "pdd", "doctor")
	if err == nil {
		t.Fatalf("doctor should report R8 findings:\n%s", out)
	}
	for _, want := range []string{"[R8]", "pandorx.chat/v9", "cm_no_identity", `task "task-a"`, "prov…", "ghost-task", "cs_missing", "cm_unsequenced"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor output does not contain %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "prov-orphan") {
		t.Errorf("doctor printed the whole provider handle:\n%s", out)
	}
	if after := fileHash(t, path); after != before {
		t.Fatal("doctor modified the workspace database; R8 must be read-only")
	}
}

// TestPddDoctorChatCleanWorkspace proves a readable, attributed and sequenced
// conversation produces no R8 finding.
func TestPddDoctorChatCleanWorkspace(t *testing.T) {
	root, db := newChatDoctorWorkspace(t)
	ctx := context.Background()
	repo := chatsqlite.NewChatRepositorySQLite(db)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "cs_clean", WorkspaceDir: root}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveMessage(ctx, &chat.ChatMessage{ID: "cm_clean", SessionID: "cs_clean", Role: chat.ChatRoleUser, Content: "hello", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}

	out, err := executePDDTestCommand(t, root, "pdd", "doctor")
	if err != nil {
		t.Fatalf("doctor on a clean workspace = %q, %v", out, err)
	}
	if !strings.Contains(out, "No stale items found.") {
		t.Fatalf("doctor on a clean workspace = %q, want no findings", out)
	}
}
