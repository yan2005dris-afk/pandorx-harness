package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	chatsqlite "github.com/yan2005dris-afk/pandorx/internal/chat/adapters/sqlite"
	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	orchs "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func runSessionCommand(t *testing.T, args ...string) string {
	t.Helper()
	cmd := newSessionCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("session %v: %v (%s)", args, err, out.String())
	}
	return out.String()
}

// seedChatSession stores a conversation with an optional provider handle.
func seedChatSession(t *testing.T, db *platsqlite.DB, id, handle string) {
	t.Helper()
	repo := chatsqlite.NewChatRepositorySQLite(db)
	ctx := context.Background()
	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: id, WorkspaceDir: "/w"}); err != nil {
		t.Fatal(err)
	}
	if handle != "" {
		if err := repo.SetProviderSessionID(ctx, id, handle); err != nil {
			t.Fatal(err)
		}
	}
}

// seedLineageSession stores a lineage with one step that keeps handle.
func seedLineageSession(t *testing.T, db *platsqlite.DB, id, handle string) {
	t.Helper()
	l := orchestration.NewLineage(id, "flow", "task")
	if err := l.AppendStep(&orchestration.StepRecord{
		Schema: "pandorx.step/v1", StepID: "s_" + id, LineageID: id, Sequence: 0,
		Kind: orchestration.StepKindPlanner, Provider: "claude", Model: "sonnet",
		StartedAt: time.Now().UTC(), Output: "plan", PromptHash: "h", ProviderSessionID: handle,
	}); err != nil {
		t.Fatal(err)
	}
	if err := orchs.NewLineageStoreSQLite(db).Save(context.Background(), l); err != nil {
		t.Fatal(err)
	}
}

func dbFileHash(t *testing.T, path string) [32]byte {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return sha256.Sum256(content)
}

// TestSessionReconcileDryRunApplyAndIdempotent runs the whole lifecycle: the
// dry run reports without writing, --apply closes both owners, and a second
// apply finds nothing because the reported handle is never reused.
func TestSessionReconcileDryRunApplyAndIdempotent(t *testing.T) {
	workspace := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	seedChatSession(t, db, "cs_orphan", "prov-orphan-123456")
	seedLineageSession(t, db, "lin-orphan", "lineage-orphan-987654")
	if _, err := db.ExecContext(ctx,
		`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, state, lineage_id, created_at) VALUES ('job-orphan', 1, 'implementer', 'p', 'm', 't', 'failed', 'lin-orphan', ?)`,
		time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PANDORX_DB", dbPath)

	before := dbFileHash(t, dbPath)
	dry := runSessionCommand(t, "reconcile", "--workspace", workspace)
	for _, want := range []string{
		"owner=chat/cs_orphan", "reason=no_messages",
		"owner=lineage/lin-orphan", "reason=job_terminal",
		"closed=false", "applied=false sessions=2 closed=0",
	} {
		if !strings.Contains(dry, want) {
			t.Errorf("dry run does not contain %q:\n%s", want, dry)
		}
	}
	for _, handle := range []string{"prov-orphan-123456", "lineage-orphan-987654"} {
		if strings.Contains(dry, handle) {
			t.Errorf("dry run printed the whole handle %q:\n%s", handle, dry)
		}
	}
	if after := dbFileHash(t, dbPath); after != before {
		t.Fatal("the dry run modified the workspace database")
	}

	applied := runSessionCommand(t, "reconcile", "--workspace", workspace, "--apply")
	if !strings.Contains(applied, "applied=true sessions=2 closed=2") || strings.Contains(applied, "closed=false") {
		t.Fatalf("apply = %q, want the two sessions closed", applied)
	}
	again := runSessionCommand(t, "reconcile", "--workspace", workspace, "--apply")
	if !strings.Contains(again, "applied=true sessions=0 closed=0") {
		t.Fatalf("second apply = %q, want nothing left to close", again)
	}

	db, err = platsqlite.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sess, err := chatsqlite.NewChatRepositorySQLite(db).GetSession(ctx, "cs_orphan")
	if err != nil || sess == nil {
		t.Fatalf("GetSession(cs_orphan) = (%v, %v)", sess, err)
	}
	if sess.EffectiveProviderSession() != nil {
		t.Error("the chat handle survived reconciliation")
	}
	l, err := orchs.NewLineageStoreSQLite(db).Load(ctx, "lin-orphan")
	if err != nil || l == nil {
		t.Fatalf("Load(lin-orphan) = (%v, %v)", l, err)
	}
	if !l.ProviderSessionClosed("lineage-orphan-987654") {
		t.Error("the lineage handle has no tombstone after reconciliation")
	}
}

// TestSessionReconcileJSONAndAbsentOwner proves the JSON report is redacted
// and that a conversation surviving only as messages is reported as an absent
// owner, never closed.
func TestSessionReconcileJSONAndAbsentOwner(t *testing.T) {
	workspace := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	seedChatSession(t, db, "cs_orphan", "prov-orphan-123456")
	seedLineageSession(t, db, "lin-nojob", "session-nojob")
	if _, err := db.ExecContext(context.Background(),
		`INSERT INTO chat_messages (session_id, id, created_at, payload) VALUES ('cs_gone', 'cm_gone', ?, '{}')`,
		time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PANDORX_DB", dbPath)

	raw := runSessionCommand(t, "reconcile", "--workspace", workspace, "--json")
	var report sessionReconcileReport
	if err := json.Unmarshal([]byte(raw), &report); err != nil {
		t.Fatalf("json report = %q: %v", raw, err)
	}
	if report.Applied || len(report.Sessions) != 3 || report.Closed != 0 {
		t.Fatalf("report = %+v, want three sessions and nothing closed", report)
	}
	reasons := map[string]sessionReconcileEntry{}
	for _, entry := range report.Sessions {
		reasons[entry.OwnerID] = entry
	}
	if got := reasons["cs_orphan"]; got.Reason != string(orchestration.SessionOrphanNoMessages) || got.Handle == "" || got.Handle == "prov-orphan-123456" {
		t.Errorf("cs_orphan = %+v, want a redacted no_messages handle", got)
	}
	if got := reasons["lin-nojob"]; got.Reason != string(orchestration.SessionOrphanJobAbsent) {
		t.Errorf("lin-nojob = %+v, want job_absent", got)
	}
	if got := reasons["cs_gone"]; got.Reason != string(orchestration.SessionOrphanOwnerAbsent) || got.OwnerExists || got.Closed {
		t.Errorf("cs_gone = %+v, want an absent owner that is not closed", got)
	}
}
