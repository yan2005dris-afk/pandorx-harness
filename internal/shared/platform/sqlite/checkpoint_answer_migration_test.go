package sqlite_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// delegationJobsShape returns the column definitions of delegation_jobs so a
// fresh and an upgraded workspace can be compared exactly.
func delegationJobsShape(t *testing.T, db *sqlite.DB) []string {
	t.Helper()
	return queryStrings(t, db, `SELECT name || ' ' || type || ' notnull=' || "notnull" || ' default=' || COALESCE(dflt_value, '')
		FROM pragma_table_info('delegation_jobs') ORDER BY name`)
}

// TestWorkspaceV20MigratesCheckpointAnswerColumns upgrades a v20 workspace that
// holds a paused Job: the four answer columns are added, the row is preserved
// with NULLs, the shape equals a fresh workspace, the pre-migration backup is a
// rollback copy, and a second open is a no-op.
func TestWorkspaceV20MigratesCheckpointAnswerColumns(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pandorx.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open fresh workspace: %v", err)
	}
	fresh := delegationJobsShape(t, db)
	if _, err := db.Exec(`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, state, question, created_at)
		VALUES ('legacy-paused', 1, 'implementer', 'mock', 'test', 'legacy work', 'needs_input', 'Legacy question?', CURRENT_TIMESTAMP)`); err != nil {
		t.Fatalf("seed paused job: %v", err)
	}
	for _, stmt := range []string{
		`ALTER TABLE delegation_jobs DROP COLUMN checkpoint_id`,
		`ALTER TABLE delegation_jobs DROP COLUMN answer_command_id`,
		`ALTER TABLE delegation_jobs DROP COLUMN answered_by`,
		`ALTER TABLE delegation_jobs DROP COLUMN answered_at`,
		`UPDATE schema_migrations SET version = 20 WHERE scope = 'workspace'`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed v20 workspace: %s: %v", stmt, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v20 workspace: %v", err)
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
		var state, question string
		var checkpoint, command, answeredBy, answeredAt any
		if err := migrated.QueryRow(`SELECT state, question, checkpoint_id, answer_command_id, answered_by, answered_at
			FROM delegation_jobs WHERE id = 'legacy-paused'`).
			Scan(&state, &question, &checkpoint, &command, &answeredBy, &answeredAt); err != nil {
			t.Fatalf("%s read preserved job: %v", step, err)
		}
		if state != "needs_input" || question != "Legacy question?" || checkpoint != nil || command != nil || answeredBy != nil || answeredAt != nil {
			t.Fatalf("%s preserved job = %s/%s/%v/%v/%v/%v", step, state, question, checkpoint, command, answeredBy, answeredAt)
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
	if err != nil || version != 20 {
		t.Fatalf("backup version = %d (err %v), want the v20 rollback copy", version, err)
	}
	var hasColumn int
	if err := backup.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'checkpoint_id'`).Scan(&hasColumn); err != nil || hasColumn != 0 {
		t.Fatalf("backup checkpoint column = %d (err %v), want the pre-migration shape", hasColumn, err)
	}
}
