package sqlite_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

// TestWorkspaceV22MigratesHumanAnswerPending is A32.3: a v22 workspace gains the
// pending-answer marker with a conservative backfill, keeps every row, matches
// the fresh shape, leaves a rollback copy, and a second open is a no-op.
func TestWorkspaceV22MigratesHumanAnswerPending(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open fresh workspace: %v", err)
	}
	fresh := delegationJobsShape(t, db)
	for _, row := range []struct {
		id, state, command, nextAttempt string
	}{
		{"pending-answer", "queued", "cmd-pending", "NULL"},
		{"retry-after-answer", "queued", "cmd-retry", "CURRENT_TIMESTAMP"},
		{"never-answered", "queued", "", "NULL"},
		{"answered-terminal", "done", "cmd-done", "NULL"},
		{"replaced-pause", "needs_input", "cmd-old", "NULL"},
	} {
		if _, err := db.Exec(`INSERT INTO delegation_jobs
			(id, seq, role, provider, model, task, state, answer_command_id, next_attempt_at, created_at)
			VALUES (?, (SELECT COALESCE(MAX(seq), 0) + 1 FROM delegation_jobs), 'implementer', 'mock', 'm', 'work', ?, ?, `+row.nextAttempt+`, CURRENT_TIMESTAMP)`,
			row.id, row.state, nullStringForMigration(row.command)); err != nil {
			t.Fatalf("seed %s: %v", row.id, err)
		}
	}
	if _, err := db.Exec(`ALTER TABLE delegation_jobs DROP COLUMN human_answer_pending`); err != nil {
		t.Fatalf("seed v22 shape: %v", err)
	}
	if _, err := db.Exec(`UPDATE schema_migrations SET version = 22 WHERE scope = 'workspace'`); err != nil {
		t.Fatalf("mark v22: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v22 workspace: %v", err)
	}

	wantMarkers := map[string]int{
		"pending-answer":     1,
		"retry-after-answer": 0,
		"never-answered":     0,
		"answered-terminal":  0,
		"replaced-pause":     0,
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
		if shape := delegationJobsShape(t, migrated); !reflect.DeepEqual(shape, fresh) {
			t.Fatalf("%s shape differs from fresh: %v (want %v)", step, shape, fresh)
		}
		for id, want := range wantMarkers {
			var got int
			if err := migrated.QueryRow(`SELECT human_answer_pending FROM delegation_jobs WHERE id = ?`, id).Scan(&got); err != nil {
				t.Fatalf("%s read %s: %v", step, id, err)
			}
			if got != want {
				t.Fatalf("%s %s marker = %d, want %d", step, id, got, want)
			}
		}
		if result := integrityCheck(t, migrated); result != "ok" {
			t.Fatalf("%s integrity = %q", step, result)
		}
		_ = migrated.Close()
	}

	backups, err := os.ReadDir(filepath.Join(dir, "backups"))
	if err != nil {
		t.Fatalf("read pre-migration backups: %v", err)
	}
	backupPath := ""
	for _, entry := range backups {
		if strings.HasSuffix(entry.Name(), ".db") {
			backupPath = filepath.Join(dir, "backups", entry.Name())
			break
		}
	}
	if backupPath == "" {
		t.Fatalf("expected a pre-migration database backup, entries %v", backups)
	}
	backup, err := sqlite.OpenReadOnly(backupPath)
	if err != nil {
		t.Fatalf("open pre-migration backup: %v", err)
	}
	defer backup.Close()
	version, err := backup.SchemaVersion(context.Background(), sqlite.ScopeWorkspace)
	if err != nil || version != 22 {
		t.Fatalf("backup version = %d (err %v), want the v22 rollback copy", version, err)
	}
	var hasColumn int
	if err := backup.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'human_answer_pending'`).Scan(&hasColumn); err != nil || hasColumn != 0 {
		t.Fatalf("backup marker column = %d (err %v), want the pre-migration shape", hasColumn, err)
	}
}

// nullStringForMigration keeps the seeded command id NULL when empty.
func nullStringForMigration(value string) any {
	if value == "" {
		return nil
	}
	return value
}
