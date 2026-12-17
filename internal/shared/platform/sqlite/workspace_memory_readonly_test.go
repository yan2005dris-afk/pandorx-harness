package sqlite_test

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestOpenReadOnlyWarnsForPendingWorkspaceMigrationWithoutMutation(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open initial db: %v", err)
	}
	legacy := `{"schema":"pandorx.decision/v1","id":"legacy-pattern","category":"pattern","title":"Legacy","content":"Legacy content","source":"derived","evidence":["docs/source.md"]}`
	if _, err := db.Exec(`INSERT INTO project_decisions (id, category, title, payload, updated_at) VALUES ('legacy-pattern', 'pattern', 'Legacy', ?, CURRENT_TIMESTAMP)`, legacy); err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}
	if _, err := db.Exec(`UPDATE schema_migrations SET version = 1 WHERE scope = 'workspace'`); err != nil {
		t.Fatalf("set old schema version: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close initial db: %v", err)
	}

	warning := captureReadOnlyWarning(t, dbPath)
	if !strings.Contains(warning, fmt.Sprintf("older than %d", platsqlite.WorkspaceSchemaVersion())) || !strings.Contains(warning, "continuing with legacy data") {
		t.Fatalf("warning = %q, expected pending migration warning", warning)
	}
	readOnlyDB, err := platsqlite.OpenReadOnly(dbPath)
	if err != nil {
		t.Fatalf("open read-only legacy db: %v", err)
	}
	defer readOnlyDB.Close()
	var version int
	var category, payload string
	if err := readOnlyDB.QueryRow(`SELECT version FROM schema_migrations WHERE scope = 'workspace'`).Scan(&version); err != nil {
		t.Fatalf("read schema marker in read-only mode: %v", err)
	}
	if err := readOnlyDB.QueryRow(`SELECT category, payload FROM project_decisions WHERE id = 'legacy-pattern'`).Scan(&category, &payload); err != nil {
		t.Fatalf("read legacy row in read-only mode: %v", err)
	}
	if version != 1 || category != "pattern" || payload != legacy {
		t.Fatalf("read-only open mutated legacy data: version=%d category=%q payload=%q", version, category, payload)
	}
}

func TestOpenReadOnlyDoesNotWarnForKnowledgeDatabase(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "knowledge.db")
	db, err := platsqlite.OpenWithConfig(platsqlite.Config{Path: dbPath, Scope: platsqlite.ScopeKnowledge})
	if err != nil {
		t.Fatalf("open knowledge db: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close knowledge db: %v", err)
	}
	if warning := captureReadOnlyWarning(t, dbPath); warning != "" {
		t.Fatalf("warning = %q, want no warning for a knowledge-scope database", warning)
	}
}

func captureReadOnlyWarning(t *testing.T, dbPath string) string {
	t.Helper()
	oldStderr := os.Stderr
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("create stderr pipe: %v", err)
	}
	os.Stderr = writer
	readOnlyDB, openErr := platsqlite.OpenReadOnly(dbPath)
	_ = writer.Close()
	os.Stderr = oldStderr
	warning, readErr := io.ReadAll(reader)
	_ = reader.Close()
	if readErr != nil {
		t.Fatalf("read captured warning: %v", readErr)
	}
	if openErr != nil {
		t.Fatalf("open database read-only: %v", openErr)
	}
	if err := readOnlyDB.Close(); err != nil {
		t.Fatalf("close database read-only: %v", err)
	}
	return string(warning)
}
