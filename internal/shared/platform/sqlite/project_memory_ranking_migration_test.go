package sqlite_test

import (
	"path/filepath"
	"testing"

	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestProjectMemoryRankingMigrationBackfillsMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "project.db")
	db, err := platsqlite.Open(path, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO project_decisions(id, category, title, payload, updated_at) VALUES ('ranked', 'constraint', 'Rule', '{"content":"rule"}', CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE schema_migrations SET version = 3 WHERE scope = 'workspace'`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = platsqlite.Open(path, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version int
	if err := db.QueryRow(`SELECT version FROM schema_migrations WHERE scope='workspace'`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != platsqlite.WorkspaceSchemaVersion() {
		t.Fatalf("schema version = %d, want %d", version, platsqlite.WorkspaceSchemaVersion())
	}
	var importance float64
	var count int
	var last any
	if err := db.QueryRow(`SELECT importance, access_count, last_accessed_at FROM project_decisions WHERE id='ranked'`).Scan(&importance, &count, &last); err != nil {
		t.Fatal(err)
	}
	if importance != .9 || count != 0 || last != nil {
		t.Fatalf("ranking metadata = (%v, %d, %v), want (.9, 0, nil)", importance, count, last)
	}
}
