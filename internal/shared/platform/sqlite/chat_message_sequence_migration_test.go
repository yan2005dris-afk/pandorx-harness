package sqlite_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// chatMessagesShape returns the chat_messages column definitions and index
// names so a fresh and an upgraded workspace can be compared exactly.
func chatMessagesShape(t *testing.T, db *sqlite.DB) (columns, indexes []string) {
	t.Helper()
	columns = queryStrings(t, db, `SELECT name || ' ' || type || ' notnull=' || "notnull" || ' default=' || COALESCE(dflt_value, '')
		FROM pragma_table_info('chat_messages') ORDER BY cid`)
	indexes = queryStrings(t, db, `SELECT name FROM pragma_index_list('chat_messages') ORDER BY name`)
	return columns, indexes
}

// seedV19ChatMessages turns a fresh workspace into a v19 one with a legacy
// conversation: no seq column nor its index, version 19, and four messages
// whose old reader order was (created_at, id). It returns that old order.
func seedV19ChatMessages(t *testing.T, db *sqlite.DB) []string {
	t.Helper()
	const base = "2026-01-02T03:04:05Z"
	for _, stmt := range []string{
		`DROP INDEX IF EXISTS idx_chat_messages_session_seq`,
		`ALTER TABLE chat_messages DROP COLUMN seq`,
		`UPDATE schema_migrations SET version = 19 WHERE scope = 'workspace'`,
		`INSERT INTO chat_sessions (id, payload, updated_at) VALUES ('cs_v19', '{"schema":"pandorx.chat/v1","id":"cs_v19","workspace_dir":"/tmp/legacy","updated_at":"` + base + `","message_count":4}', '` + base + `')`,
		// cm_b and cm_a share a timestamp: the old order broke the tie by id.
		`INSERT INTO chat_messages (session_id, id, created_at, payload) VALUES ('cs_v19', 'cm_b', '` + base + `', '{"schema":"pandorx.chat/v1","id":"cm_b","session_id":"cs_v19","role":"user","content":"b","created_at":"` + base + `"}')`,
		`INSERT INTO chat_messages (session_id, id, created_at, payload) VALUES ('cs_v19', 'cm_a', '` + base + `', '{"schema":"pandorx.chat/v1","id":"cm_a","session_id":"cs_v19","role":"assistant","content":"a","created_at":"` + base + `"}')`,
		`INSERT INTO chat_messages (session_id, id, created_at, payload) VALUES ('cs_v19', 'cm_early', '2026-01-02T02:00:00Z', '{"id":"cm_early","session_id":"cs_v19","role":"user","content":"early","created_at":"2026-01-02T02:00:00Z"}')`,
		`INSERT INTO chat_messages (session_id, id, created_at, payload) VALUES ('cs_v19', 'cm_late', '2026-01-02T04:00:00Z', '{"schema":"pandorx.chat/v2","id":"cm_late","session_id":"cs_v19","role":"assistant","content":"late","created_at":"2026-01-02T04:00:00Z"}')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed v19 workspace: %s: %v", stmt, err)
		}
	}
	return []string{"cm_early", "cm_a", "cm_b", "cm_late"}
}

// TestWorkspaceV19MigratesChatMessageSequence upgrades a v19 workspace with a
// legacy conversation: the seq column is added, backfilled from the old
// (created_at, id) order, indexed, and the shape equals a fresh workspace. A
// second open changes nothing.
func TestWorkspaceV19MigratesChatMessageSequence(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open fresh workspace: %v", err)
	}
	freshColumns, freshIndexes := chatMessagesShape(t, db)
	wantOrder := seedV19ChatMessages(t, db)
	if err := db.Close(); err != nil {
		t.Fatalf("close v19 workspace: %v", err)
	}

	for _, step := range []string{"migrate", "reopen"} {
		migrated, err := sqlite.Open(dbPath)
		if err != nil {
			t.Fatalf("%s workspace: %v", step, err)
		}
		version, err := migrated.SchemaVersion(context.Background(), sqlite.ScopeWorkspace)
		if err != nil || version != sqlite.WorkspaceSchemaVersion() {
			t.Fatalf("%s schema version = %d (err %v), want %d", step, version, err, sqlite.WorkspaceSchemaVersion())
		}
		columns, indexes := chatMessagesShape(t, migrated)
		if !reflect.DeepEqual(columns, freshColumns) || !reflect.DeepEqual(indexes, freshIndexes) {
			t.Fatalf("%s shape differs from fresh: columns %v, indexes %v", step, columns, indexes)
		}
		if got := queryStrings(t, migrated, `SELECT id FROM chat_messages WHERE session_id = 'cs_v19' ORDER BY seq`); !reflect.DeepEqual(got, wantOrder) {
			t.Fatalf("%s order = %v, want the old reader order %v", step, got, wantOrder)
		}
		var distinct int
		if err := migrated.QueryRow(`SELECT COUNT(DISTINCT seq) FROM chat_messages WHERE session_id = 'cs_v19'`).Scan(&distinct); err != nil || distinct != len(wantOrder) {
			t.Fatalf("%s distinct sequences = %d (err %v), want %d", step, distinct, err, len(wantOrder))
		}
		var latePayload string
		if err := migrated.QueryRow(`SELECT payload FROM chat_messages WHERE id = 'cm_late'`).Scan(&latePayload); err != nil {
			t.Fatalf("%s read preserved payload: %v", step, err)
		}
		if !strings.Contains(latePayload, `"schema":"pandorx.chat/v2"`) {
			t.Fatalf("%s payload was rewritten: %s", step, latePayload)
		}
		_ = migrated.Close()
	}

	backups, err := os.ReadDir(filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("read pre-migration backups: %v", err)
	}
	if len(backups) == 0 {
		t.Fatal("expected a VACUUM INTO backup before the v19 -> v20 migration")
	}
}

// TestWorkspaceV19ChatMigrationRollsBackOnFailure injects a failure during the
// sequence backfill: the version claim, the new column and the backfill roll
// back together, the legacy rows stay untouched, and a later open migrates.
func TestWorkspaceV19ChatMigrationRollsBackOnFailure(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "pandorx.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open fresh workspace: %v", err)
	}
	wantOrder := seedV19ChatMessages(t, db)
	if _, err := db.Exec(`CREATE TRIGGER abort_chat_backfill BEFORE UPDATE ON chat_messages
		BEGIN SELECT RAISE(ABORT, 'injected chat backfill failure'); END;`); err != nil {
		t.Fatalf("create abort trigger: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v19 workspace: %v", err)
	}

	if _, err := sqlite.Open(dbPath); err == nil || !strings.Contains(err.Error(), "backfill chat_messages.seq") {
		t.Fatalf("migration error = %v, want the injected backfill failure", err)
	}

	readOnly, err := sqlite.OpenReadOnly(dbPath)
	if err != nil {
		t.Fatalf("open read-only after failed migration: %v", err)
	}
	version, err := readOnly.SchemaVersion(context.Background(), sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("read schema version after failed migration: %v", err)
	}
	var hasSeq, rows int
	if err := readOnly.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('chat_messages') WHERE name = 'seq'`).Scan(&hasSeq); err != nil {
		t.Fatalf("inspect seq after failed migration: %v", err)
	}
	if err := readOnly.QueryRow(`SELECT COUNT(*) FROM chat_messages`).Scan(&rows); err != nil {
		t.Fatalf("count rows after failed migration: %v", err)
	}
	if version != 19 || hasSeq != 0 || rows != len(wantOrder) {
		t.Fatalf("after failed migration version=%d seq=%d rows=%d, want rolled back 19 without seq and %d rows", version, hasSeq, rows, len(wantOrder))
	}
	_ = readOnly.Close()

	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	if _, err := raw.Exec(`DROP TRIGGER abort_chat_backfill`); err != nil {
		_ = raw.Close()
		t.Fatalf("drop abort trigger: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close raw database: %v", err)
	}

	retried, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("retry migration: %v", err)
	}
	defer retried.Close()
	if got := queryStrings(t, retried, `SELECT id FROM chat_messages WHERE session_id = 'cs_v19' ORDER BY seq`); !reflect.DeepEqual(got, wantOrder) {
		t.Fatalf("retried order = %v, want %v", got, wantOrder)
	}
}
