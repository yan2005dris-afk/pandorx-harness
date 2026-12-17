package sqlite_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// taskPersistenceFixture returns the path of a data-only A34 fixture file.
func taskPersistenceFixture(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join("..", "..", "..", "..", "docs", "architecture", "fixtures", "task-persistence", "v1", name)
}

func seedSQLiteFromFile(t *testing.T, dbPath, seedPath string) {
	t.Helper()
	seed, err := os.ReadFile(seedPath)
	if err != nil {
		t.Fatalf("read seed %s: %v", seedPath, err)
	}
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open seed database: %v", err)
	}
	defer raw.Close()
	if _, err := raw.Exec(string(seed)); err != nil {
		t.Fatalf("apply seed %s: %v", seedPath, err)
	}
}

// assertRevisionShape checks the v13 additions on a database: the revision
// column (INTEGER NOT NULL DEFAULT 0) and the unique subtask key.
func assertRevisionShape(t *testing.T, db *sqlite.DB) {
	t.Helper()
	var typ, dflt string
	var notNull int
	if err := db.QueryRow(`SELECT type, "notnull", COALESCE(dflt_value, '') FROM pragma_table_info('tasks') WHERE name = 'revision'`).Scan(&typ, &notNull, &dflt); err != nil {
		t.Fatalf("read tasks.revision shape: %v", err)
	}
	if typ != "INTEGER" || notNull != 1 || dflt != "0" {
		t.Fatalf("tasks.revision = %s notnull=%d default=%q, want INTEGER NOT NULL DEFAULT 0", typ, notNull, dflt)
	}
	var uniqueIndex int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_subtasks_task_seq'`).Scan(&uniqueIndex); err != nil {
		t.Fatalf("check unique subtask index: %v", err)
	}
	if uniqueIndex != 1 {
		t.Fatalf("idx_subtasks_task_seq count = %d, want 1", uniqueIndex)
	}
}

// TestWorkspaceV12FixtureMigratesTaskRevision upgrades the v12 board seed to
// v13 on a temporary database and checks data preservation, the pre-migration
// backup and fresh equivalence. Rollback means an old-shaped reader (explicit
// columns without revision) keeps working; the column is never dropped.
func TestWorkspaceV12FixtureMigratesTaskRevision(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	seedSQLiteFromFile(t, dbPath, taskPersistenceFixture(t, "workspace_v12_seed.sql"))

	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("migrate v12 workspace: %v", err)
	}
	defer db.Close()
	if version, err := db.SchemaVersion(context.Background(), sqlite.ScopeWorkspace); err != nil || version != sqlite.WorkspaceSchemaVersion() {
		t.Fatalf("workspace schema version = %d (err %v), want %d", version, err, sqlite.WorkspaceSchemaVersion())
	}
	assertRevisionShape(t, db)

	var tasks, nonZeroRevisions int
	if err := db.QueryRow(`SELECT COUNT(*), COUNT(*) FILTER (WHERE revision != 0) FROM tasks`).Scan(&tasks, &nonZeroRevisions); err != nil {
		t.Fatalf("count tasks: %v", err)
	}
	if tasks != 3 || nonZeroRevisions != 0 {
		t.Fatalf("tasks = %d (non-zero revisions = %d), want 3 rows at revision 0 without backfill", tasks, nonZeroRevisions)
	}
	var status, planMarkdown, jobID string
	if err := db.QueryRow(`SELECT status, plan_markdown FROM tasks WHERE slug = 'dual-store-item'`).Scan(&status, &planMarkdown); err != nil {
		t.Fatalf("read preserved task: %v", err)
	}
	if err := db.QueryRow(`SELECT job_id FROM subtasks WHERE id = 'task-dual-store-item-sub-1'`).Scan(&jobID); err != nil {
		t.Fatalf("read preserved subtask: %v", err)
	}
	if status != "progress" || !strings.Contains(planMarkdown, "Cuerpo del espejo") || jobID != "job-demo-1" {
		t.Fatalf("migration lost data: status=%q plan=%q job=%q", status, planMarkdown, jobID)
	}

	// An old-shaped reader with an explicit column list still reads the rows.
	var oldReader int
	if err := db.QueryRow(`SELECT COUNT(*) FROM (SELECT id, slug, title, plan_markdown, status, chat_session_id, lineage_id, review_verdict, created_at, updated_at FROM tasks)`).Scan(&oldReader); err != nil || oldReader != 3 {
		t.Fatalf("old-shaped reader count = %d (err %v), want 3", oldReader, err)
	}

	backups, err := os.ReadDir(filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("read pre-migration backups: %v", err)
	}
	if len(backups) == 0 {
		t.Fatal("expected a VACUUM INTO backup before the v12 -> v13 migration")
	}

	fresh, err := sqlite.Open(filepath.Join(t.TempDir(), "fresh.db"))
	if err != nil {
		t.Fatalf("open fresh workspace: %v", err)
	}
	defer fresh.Close()
	assertRevisionShape(t, fresh)
}

// TestWorkspaceMigrationRejectsDuplicateSubtaskSeq keeps data loss out of the
// v13 upgrade: duplicate (task_id, seq) rows abort the migration, roll back the
// version claim and stay untouched.
func TestWorkspaceMigrationRejectsDuplicateSubtaskSeq(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "pandorx.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open fresh workspace: %v", err)
	}
	for _, stmt := range []string{
		`DROP INDEX idx_subtasks_task_seq`,
		`INSERT INTO tasks (id, slug, title, status, created_at, updated_at) VALUES ('task-dup', 'dup', 'Dup', 'plan', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`INSERT INTO subtasks (id, task_id, seq, title, created_at, updated_at) VALUES ('sub-a', 'task-dup', 1, 'A', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`INSERT INTO subtasks (id, task_id, seq, title, created_at, updated_at) VALUES ('sub-b', 'task-dup', 1, 'B', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		`UPDATE schema_migrations SET version = 12 WHERE scope = 'workspace'`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close seeded workspace: %v", err)
	}

	if _, err := sqlite.Open(dbPath); err == nil || !strings.Contains(err.Error(), "duplicate (task_id, seq)") {
		t.Fatalf("migration error = %v, want an actionable duplicate subtask error", err)
	}

	readOnly, err := sqlite.OpenReadOnly(dbPath)
	if err != nil {
		t.Fatalf("open read-only after failed migration: %v", err)
	}
	defer readOnly.Close()
	version, err := readOnly.SchemaVersion(context.Background(), sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("read schema version after failed migration: %v", err)
	}
	var subtasks int
	if err := readOnly.QueryRow(`SELECT COUNT(*) FROM subtasks WHERE task_id = 'task-dup'`).Scan(&subtasks); err != nil {
		t.Fatalf("count preserved subtasks: %v", err)
	}
	if version != 12 || subtasks != 2 {
		t.Fatalf("after failed migration version=%d subtasks=%d, want rolled back 12 with both rows preserved", version, subtasks)
	}
}
