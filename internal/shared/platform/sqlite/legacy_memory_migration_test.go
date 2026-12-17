package sqlite_test

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestLegacyMemoryMigrationDropsEmptyTables(t *testing.T) {
	path := seedWorkspaceAtMemoryRemovalVersion(t, false)
	db, err := sqlite.Open(path, sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open workspace with empty legacy tables: %v", err)
	}
	defer db.Close()

	for _, table := range []string{"memories", "memories_fts", "vector_embeddings"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&count); err != nil {
			t.Fatalf("inspect %s: %v", table, err)
		}
		if count != 0 {
			t.Errorf("legacy table %q still exists", table)
		}
	}
	var version int
	if err := db.QueryRow(`SELECT version FROM schema_migrations WHERE scope = 'workspace'`).Scan(&version); err != nil {
		t.Fatalf("read workspace schema version: %v", err)
	}
	if version != sqlite.WorkspaceSchemaVersion() {
		t.Fatalf("workspace schema version = %d, want %d", version, sqlite.WorkspaceSchemaVersion())
	}
}

func TestLegacyMemoryMigrationExportsAndAbortsWhenRowsExist(t *testing.T) {
	path := seedWorkspaceAtMemoryRemovalVersion(t, true)
	db, err := sqlite.Open(path, sqlite.ScopeWorkspace)
	if err == nil {
		_ = db.Close()
		t.Fatal("expected migration to abort for non-empty legacy memories")
	}
	if !strings.Contains(err.Error(), "legacy memories table contains 1 rows") || !strings.Contains(err.Error(), "migration aborted") {
		t.Fatalf("unexpected migration error: %v", err)
	}

	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	defer raw.Close()
	var version int
	if err := raw.QueryRow(`SELECT version FROM schema_migrations WHERE scope = 'workspace'`).Scan(&version); err != nil {
		t.Fatalf("read workspace schema version after abort: %v", err)
	}
	if version != 2 {
		t.Fatalf("workspace schema version after abort = %d, want 2", version)
	}
	var memories int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM memories`).Scan(&memories); err != nil || memories != 1 {
		t.Fatalf("legacy memories after abort = %d, err = %v", memories, err)
	}
	var embeddings int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM vector_embeddings`).Scan(&embeddings); err != nil || embeddings != 0 {
		t.Fatalf("legacy vector table changed after abort: count = %d, err = %v", embeddings, err)
	}

	paths, err := filepath.Glob(filepath.Join(filepath.Dir(path), "backups", "memories-legacy-*.json"))
	if err != nil {
		t.Fatalf("find legacy memory export: %v", err)
	}
	if len(paths) != 1 {
		t.Fatalf("legacy memory exports = %d, want 1", len(paths))
	}
	info, err := os.Stat(paths[0])
	if err != nil {
		t.Fatalf("stat legacy memory export: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("legacy memory export mode = %04o, want 0600", got)
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatalf("read legacy memory export: %v", err)
	}
	var export struct {
		SchemaVersion int                      `json:"schema_version"`
		Columns       []string                 `json:"columns"`
		Rows          []map[string]interface{} `json:"rows"`
	}
	if err := json.Unmarshal(data, &export); err != nil {
		t.Fatalf("decode legacy memory export: %v", err)
	}
	if export.SchemaVersion != 3 || len(export.Rows) != 1 || export.Rows[0]["title"] != "Legacy title" {
		t.Fatalf("legacy export did not preserve row data: %+v", export)
	}
	if len(export.Columns) != 4 || export.Rows[0]["payload"] == nil {
		t.Fatalf("legacy export omitted columns or payload: %+v", export)
	}
}

func seedWorkspaceAtMemoryRemovalVersion(t *testing.T, withMemory bool) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "workspace.db")
	db, err := sqlite.Open(path, sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("create workspace database: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close workspace database: %v", err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open workspace database raw: %v", err)
	}
	_, err = raw.Exec(`
CREATE TABLE memories (id TEXT PRIMARY KEY, title TEXT NOT NULL, content TEXT NOT NULL, payload BLOB);
CREATE VIRTUAL TABLE memories_fts USING fts5(id UNINDEXED, title, content);
CREATE TABLE vector_embeddings (id TEXT PRIMARY KEY, vector BLOB NOT NULL);
CREATE TRIGGER trg_memories_ai AFTER INSERT ON memories BEGIN
  INSERT INTO memories_fts(id, title, content) VALUES (NEW.id, NEW.title, NEW.content);
END;
UPDATE schema_migrations SET version = 2 WHERE scope = 'workspace';`)
	if err != nil {
		_ = raw.Close()
		t.Fatalf("seed legacy tables: %v", err)
	}
	if withMemory {
		if _, err := raw.Exec(`INSERT INTO memories(id, title, content, payload) VALUES ('m1', 'Legacy title', 'Legacy body', '{"source":"legacy"}')`); err != nil {
			_ = raw.Close()
			t.Fatalf("seed legacy memory row: %v", err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close raw workspace database: %v", err)
	}
	return path
}
