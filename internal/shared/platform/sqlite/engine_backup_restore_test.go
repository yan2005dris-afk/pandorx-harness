package sqlite_test

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// TestWorkspaceMigrationBackupRestoresWithIntegrity is A48.1a: a workspace of
// an older version migrates, the snapshot taken before it restores with a
// verified integrity and its data, and a corrupted backup is detected instead
// of silently used (the documented procedure in
// docs/architecture/sqlite-migrations-backup-recovery-a48.md).
func TestWorkspaceMigrationBackupRestoresWithIntegrity(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "workspace.sqlite")

	// A legacy v6 workspace with one job, as an older binary left it.
	legacy, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open legacy workspace: %v", err)
	}
	if _, err := legacy.Exec(`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, created_at)
		VALUES ('legacy-job', 1, 'implementer', 'mock', 'm', 'task', CURRENT_TIMESTAMP);`); err != nil {
		t.Fatalf("seed legacy job: %v", err)
	}
	if _, err := legacy.Exec(`DROP TABLE IF EXISTS delegation_attempts`); err != nil {
		t.Fatalf("remove v7 table: %v", err)
	}
	if _, err := legacy.Exec(`UPDATE schema_migrations SET version = 6 WHERE scope = 'workspace'`); err != nil {
		t.Fatalf("mark workspace v6: %v", err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatalf("close legacy workspace: %v", err)
	}

	// Opening migrates it and takes the snapshot before touching the database.
	migrated, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("migrate workspace: %v", err)
	}
	var version int
	if err := migrated.QueryRow(`SELECT version FROM schema_migrations WHERE scope = 'workspace'`).Scan(&version); err != nil {
		t.Fatalf("read migrated version: %v", err)
	}
	if version != sqlite.WorkspaceSchemaVersion() {
		t.Fatalf("migrated version = %d, want %d", version, sqlite.WorkspaceSchemaVersion())
	}
	if err := migrated.Close(); err != nil {
		t.Fatalf("close migrated workspace: %v", err)
	}

	backups, err := filepath.Glob(filepath.Join(dir, "backups", "pandorx-memory-*.db"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups = %v, %v; want exactly the pre-migration snapshot", backups, err)
	}

	// The documented restore verifies the snapshot before it replaces anything.
	restoredPath := filepath.Join(t.TempDir(), "restored.sqlite")
	copyFile(t, backups[0], restoredPath)
	restored, err := sqlite.OpenReadOnly(restoredPath)
	if err != nil {
		t.Fatalf("open restored backup: %v", err)
	}
	if got := integrityCheck(t, restored); got != "ok" {
		t.Fatalf("integrity_check of the backup = %q, want ok", got)
	}
	var jobID string
	if err := restored.QueryRow(`SELECT id FROM delegation_jobs WHERE id = 'legacy-job'`).Scan(&jobID); err != nil {
		t.Fatalf("the backup lost the pre-migration data: %v", err)
	}
	if err := restored.Close(); err != nil {
		t.Fatalf("close restored backup: %v", err)
	}

	// Injected failure: a truncated backup is detected, never used.
	corruptPath := filepath.Join(t.TempDir(), "corrupt.sqlite")
	copyFile(t, backups[0], corruptPath)
	info, err := os.Stat(corruptPath)
	if err != nil {
		t.Fatalf("stat corrupt candidate: %v", err)
	}
	if err := os.Truncate(corruptPath, info.Size()/2); err != nil {
		t.Fatalf("truncate the backup: %v", err)
	}
	corrupt, err := sqlite.OpenReadOnly(corruptPath)
	if err != nil {
		return // an unopenable file is a detection too
	}
	defer func() { _ = corrupt.Close() }()
	if got := integrityCheck(t, corrupt); got == "ok" {
		t.Fatal("a truncated backup passed integrity_check")
	}
}

// integrityCheck runs PRAGMA integrity_check, folding an engine error into the
// result so a corrupt file is a value, not a crash.
func integrityCheck(t *testing.T, db *sqlite.DB) string {
	t.Helper()
	var result string
	if err := db.QueryRow(`PRAGMA integrity_check;`).Scan(&result); err != nil {
		return "error: " + err.Error()
	}
	return result
}

// copyFile duplicates a file byte for byte.
func copyFile(t *testing.T, from, to string) {
	t.Helper()
	src, err := os.Open(from)
	if err != nil {
		t.Fatalf("open %s: %v", from, err)
	}
	defer func() { _ = src.Close() }()
	dst, err := os.Create(to)
	if err != nil {
		t.Fatalf("create %s: %v", to, err)
	}
	defer func() { _ = dst.Close() }()
	if _, err := io.Copy(dst, src); err != nil {
		t.Fatalf("copy %s to %s: %v", from, to, err)
	}
}
