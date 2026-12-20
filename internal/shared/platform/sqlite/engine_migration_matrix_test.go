package sqlite_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// TestWorkspaceVersionMarkerMatrixMigratesAndRestores is A48.2: every version
// marker the binary can find migrates to the current schema, preserves data,
// keeps integrity and leaves a restorable pre-migration snapshot.
//
// The marker is set on a current schema, so this exercises the version gate,
// the backup point and the restore, not each historical DDL: the repository
// keeps no historical schema fixtures (declared limit in
// docs/architecture/sqlite-migrations-backup-recovery-a48.md).
func TestWorkspaceVersionMarkerMatrixMigratesAndRestores(t *testing.T) {
	for version := 1; version < sqlite.WorkspaceSchemaVersion(); version++ {
		t.Run(fmt.Sprintf("v%d", version), func(t *testing.T) {
			dir := t.TempDir()
			dbPath := filepath.Join(dir, "workspace.sqlite")
			db, err := sqlite.Open(dbPath)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			if _, err := db.Exec(`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, created_at)
				VALUES ('matrix-job', 1, 'implementer', 'mock', 'm', 'task', CURRENT_TIMESTAMP);`); err != nil {
				t.Fatalf("seed job: %v", err)
			}
			if _, err := db.Exec(`UPDATE schema_migrations SET version = ? WHERE scope = 'workspace'`, version); err != nil {
				t.Fatalf("mark v%d: %v", version, err)
			}
			if err := db.Close(); err != nil {
				t.Fatalf("close: %v", err)
			}

			migrated, err := sqlite.Open(dbPath)
			if err != nil {
				t.Fatalf("migrate v%d: %v", version, err)
			}
			var got int
			if err := migrated.QueryRow(`SELECT version FROM schema_migrations WHERE scope = 'workspace'`).Scan(&got); err != nil {
				t.Fatalf("read version: %v", err)
			}
			if got != sqlite.WorkspaceSchemaVersion() {
				t.Fatalf("version = %d, want %d", got, sqlite.WorkspaceSchemaVersion())
			}
			var job string
			if err := migrated.QueryRow(`SELECT id FROM delegation_jobs WHERE id = 'matrix-job'`).Scan(&job); err != nil {
				t.Fatalf("the migration lost the job: %v", err)
			}
			if result := integrityCheck(t, migrated); result != "ok" {
				t.Fatalf("integrity after migration = %q", result)
			}
			if err := migrated.Close(); err != nil {
				t.Fatalf("close migrated: %v", err)
			}

			backups, err := filepath.Glob(filepath.Join(dir, "backups", "pandorx-memory-*.db"))
			if err != nil || len(backups) != 1 {
				t.Fatalf("backups = %v, %v; want exactly one", backups, err)
			}
			restoredPath := filepath.Join(t.TempDir(), "restored.sqlite")
			copyFile(t, backups[0], restoredPath)
			restored, err := sqlite.OpenReadOnly(restoredPath)
			if err != nil {
				t.Fatalf("open backup: %v", err)
			}
			defer func() { _ = restored.Close() }()
			if result := integrityCheck(t, restored); result != "ok" {
				t.Fatalf("integrity of the backup = %q", result)
			}
			if err := restored.QueryRow(`SELECT id FROM delegation_jobs WHERE id = 'matrix-job'`).Scan(&job); err != nil {
				t.Fatalf("the backup lost the job: %v", err)
			}
		})
	}
}

// TestWorkspaceMigrationAbortsWhenTheBackupFails proves the fail-closed point:
// if the snapshot cannot be written, the database is not migrated (or touched)
// and it migrates correctly once the backup point is writable again.
func TestWorkspaceMigrationAbortsWhenTheBackupFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores the directory permissions this failure needs")
	}
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "workspace.sqlite")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, created_at)
		VALUES ('abort-job', 1, 'implementer', 'mock', 'm', 'task', CURRENT_TIMESTAMP);`); err != nil {
		t.Fatalf("seed job: %v", err)
	}
	if _, err := db.Exec(`UPDATE schema_migrations SET version = 6 WHERE scope = 'workspace'`); err != nil {
		t.Fatalf("mark v6: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	before := hashFile(t, dbPath)

	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatalf("make the backup point unwritable: %v", err)
	}
	defer func() { _ = os.Chmod(dir, 0o700) }()
	if failed, err := sqlite.Open(dbPath); err == nil {
		_ = failed.Close()
		t.Fatal("opening migrated a workspace without writing its pre-migration backup")
	}
	if after := hashFile(t, dbPath); after != before {
		t.Fatal("the aborted migration changed the database")
	}

	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatalf("restore the backup point: %v", err)
	}
	migrated, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("migrate after the abort: %v", err)
	}
	defer func() { _ = migrated.Close() }()
	var version int
	if err := migrated.QueryRow(`SELECT version FROM schema_migrations WHERE scope = 'workspace'`).Scan(&version); err != nil {
		t.Fatalf("read version: %v", err)
	}
	if version != sqlite.WorkspaceSchemaVersion() {
		t.Fatalf("version after the retry = %d, want %d", version, sqlite.WorkspaceSchemaVersion())
	}
	var job string
	if err := migrated.QueryRow(`SELECT id FROM delegation_jobs WHERE id = 'abort-job'`).Scan(&job); err != nil {
		t.Fatalf("the retried migration lost the job: %v", err)
	}
}
