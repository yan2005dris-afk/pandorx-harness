package sqlite_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestProjectMemoryLifecycleMigrationBacksUpAndMarksAmbiguousPatterns(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open initial db: %v", err)
	}
	legacy := map[string]any{
		"schema": "pandorx.decision/v1", "id": "legacy-pattern", "category": "pattern",
		"title": "Review the cache trade-off", "content": "The old cache choice needs review.",
		"source": "derived", "evidence": []string{"docs/decision.md"},
	}
	payload, err := json.Marshal(legacy)
	if err != nil {
		t.Fatalf("marshal legacy payload: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO project_decisions (id, category, title, payload, updated_at) VALUES (?, 'pattern', ?, ?, CURRENT_TIMESTAMP)`, "legacy-pattern", legacy["title"], string(payload)); err != nil {
		t.Fatalf("insert legacy pattern: %v", err)
	}
	if _, err := db.Exec(`UPDATE schema_migrations SET version = 1 WHERE scope = 'workspace'`); err != nil {
		t.Fatalf("reset migration marker: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close initial db: %v", err)
	}

	db, err = platsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open migrated db: %v", err)
	}
	defer db.Close()
	var category, raw string
	if err := db.QueryRow(`SELECT category, payload FROM project_decisions WHERE id = 'legacy-pattern'`).Scan(&category, &raw); err != nil {
		t.Fatalf("read migrated memory: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("decode migrated payload: %v", err)
	}
	if category != "convention" || got["category"] != "convention" {
		t.Fatalf("category = SQL %q / payload %v, want convention", category, got["category"])
	}
	if got["original_category"] != "pattern" || got["needs_review"] != true || got["migration_version"] != float64(2) {
		t.Fatalf("review metadata missing from migrated payload: %#v", got)
	}
	if got["state"] != "approved" || got["provenance"] != "repository_evidence" {
		t.Fatalf("lifecycle metadata = state %v provenance %v", got["state"], got["provenance"])
	}

	backupDir := filepath.Join(dir, "backups")
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatalf("read backup directory: %v", err)
	}
	var backupFound, snapshotFound bool
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ".db" {
			backupFound = true
		}
		if entry.Name() == "migration-2-review.json" {
			snapshotFound = true
			snapshot, err := os.ReadFile(filepath.Join(backupDir, entry.Name()))
			if err != nil {
				t.Fatalf("read audit snapshot: %v", err)
			}
			var rows []map[string]any
			if err := json.Unmarshal(snapshot, &rows); err != nil {
				t.Fatalf("decode audit snapshot: %v", err)
			}
			if len(rows) != 1 || rows[0]["id"] != "legacy-pattern" || rows[0]["content"] != legacy["content"] || rows[0]["source"] != "derived" {
				t.Fatalf("audit snapshot lacks review context: %#v", rows)
			}
			evidence, ok := rows[0]["evidence"].([]any)
			if !ok || len(evidence) != 1 || evidence[0] != "docs/decision.md" {
				t.Fatalf("audit snapshot lacks evidence sources: %#v", rows[0])
			}
		}
	}
	if !backupFound || !snapshotFound {
		t.Fatalf("backup found=%v snapshot found=%v in %s", backupFound, snapshotFound, backupDir)
	}
}

func TestProjectMemoryLifecycleMigrationAbortsWithoutBackup(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open initial db: %v", err)
	}
	if _, err := db.Exec(`UPDATE schema_migrations SET version = 1 WHERE scope = 'workspace'`); err != nil {
		t.Fatalf("reset migration marker: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close initial db: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "backups")); err != nil {
		t.Fatalf("remove backup directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "backups"), []byte("not a directory"), 0o600); err != nil {
		t.Fatalf("create backup blocker: %v", err)
	}
	if _, err := platsqlite.Open(dbPath); err == nil {
		t.Fatal("open succeeded even though the required backup could not be created")
	}
	reader, err := platsqlite.OpenReadWrite(dbPath)
	if err != nil {
		t.Fatalf("open database after aborted migration: %v", err)
	}
	defer reader.Close()
	var version int
	if err := reader.QueryRowContext(context.Background(), `SELECT version FROM schema_migrations WHERE scope = 'workspace'`).Scan(&version); err != nil {
		t.Fatalf("read marker after aborted migration: %v", err)
	}
	if version != 1 {
		t.Fatalf("schema version after failed backup = %d, want 1", version)
	}
}

func TestProjectMemoryMigrationRejectsInvalidPayloadTransactionally(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open initial db: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO project_decisions (id, category, title, payload, updated_at) VALUES ('broken', 'pattern', 'Broken', '{', CURRENT_TIMESTAMP)`); err != nil {
		t.Fatalf("insert invalid legacy row: %v", err)
	}
	if _, err := db.Exec(`UPDATE schema_migrations SET version = 1 WHERE scope = 'workspace'`); err != nil {
		t.Fatalf("reset migration marker: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close initial db: %v", err)
	}
	if _, err := platsqlite.Open(dbPath); err == nil {
		t.Fatal("open succeeded for invalid legacy payload")
	}
	db, err = platsqlite.OpenReadWrite(dbPath)
	if err != nil {
		t.Fatalf("open database after rollback: %v", err)
	}
	defer db.Close()
	var version int
	var category, payload string
	if err := db.QueryRow(`SELECT version FROM schema_migrations WHERE scope = 'workspace'`).Scan(&version); err != nil {
		t.Fatalf("read version after rollback: %v", err)
	}
	if err := db.QueryRow(`SELECT category, payload FROM project_decisions WHERE id = 'broken'`).Scan(&category, &payload); err != nil {
		t.Fatalf("read row after rollback: %v", err)
	}
	if version != 1 || category != "pattern" || payload != "{" {
		t.Fatalf("rollback left version=%d category=%q payload=%q", version, category, payload)
	}
}

func TestProjectMemoryMigrationSnapshotFailureCommitsAndRebuildsOnNextOpen(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open initial db: %v", err)
	}
	legacy := `{"schema":"pandorx.decision/v1","id":"legacy-pattern","category":"pattern","title":"Legacy","content":"Review this convention","source":"derived","evidence":["docs/source.md"]}`
	if _, err := db.Exec(`INSERT INTO project_decisions (id, category, title, payload, updated_at) VALUES ('legacy-pattern', 'pattern', 'Legacy', ?, CURRENT_TIMESTAMP)`, legacy); err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}
	if _, err := db.Exec(`UPDATE schema_migrations SET version = 1 WHERE scope = 'workspace'`); err != nil {
		t.Fatalf("set old schema version: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close initial db: %v", err)
	}

	snapshotPath := filepath.Join(dir, "backups", "migration-2-review.json")
	if err := os.MkdirAll(filepath.Dir(snapshotPath), 0o700); err != nil {
		t.Fatalf("create backup directory: %v", err)
	}
	if err := os.Remove(snapshotPath); err != nil {
		t.Fatalf("remove initial empty snapshot: %v", err)
	}
	if err := os.Mkdir(snapshotPath, 0o700); err != nil {
		t.Fatalf("block snapshot path: %v", err)
	}
	if _, err := platsqlite.Open(dbPath); err == nil || !strings.Contains(err.Error(), "publish committed memory migration snapshot") {
		t.Fatalf("open with blocked snapshot path error = %v, want snapshot publication error", err)
	}

	db, err = platsqlite.OpenReadWrite(dbPath)
	if err != nil {
		t.Fatalf("open migrated db after snapshot error: %v", err)
	}
	var version int
	var category, raw string
	if err := db.QueryRow(`SELECT version FROM schema_migrations WHERE scope = 'workspace'`).Scan(&version); err != nil {
		t.Fatalf("read committed schema version: %v", err)
	}
	if err := db.QueryRow(`SELECT category, payload FROM project_decisions WHERE id = 'legacy-pattern'`).Scan(&category, &raw); err != nil {
		t.Fatalf("read committed migration result: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close migrated db: %v", err)
	}
	if version != platsqlite.WorkspaceSchemaVersion() || category != "convention" {
		t.Fatalf("migration did not commit before snapshot failure: version=%d category=%q", version, category)
	}
	var migrated map[string]any
	if err := json.Unmarshal([]byte(raw), &migrated); err != nil {
		t.Fatalf("decode committed payload: %v", err)
	}
	if migrated["needs_review"] != true || migrated["migration_version"] != float64(2) {
		t.Fatalf("committed migration metadata = %#v", migrated)
	}

	if err := os.Remove(snapshotPath); err != nil {
		t.Fatalf("remove blocking snapshot directory: %v", err)
	}
	db, err = platsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen to rebuild missing snapshot: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close reconstructed database: %v", err)
	}
	snapshot, err := os.ReadFile(snapshotPath)
	if err != nil {
		t.Fatalf("read rebuilt snapshot: %v", err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(snapshot, &rows); err != nil {
		t.Fatalf("decode rebuilt snapshot: %v", err)
	}
	if len(rows) != 1 || rows[0]["id"] != "legacy-pattern" || rows[0]["content"] != "Review this convention" {
		t.Fatalf("rebuilt snapshot = %#v", rows)
	}
}
