package sqlite

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBackupWorkspaceMemoryDatabaseCreatesVacuumSnapshot(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "pandorx.db")
	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	defer db.Close()

	backupPath, err := db.backupWorkspaceMemoryDatabase()
	if err != nil {
		t.Fatalf("create workspace backup: %v", err)
	}
	info, err := os.Stat(backupPath)
	if err != nil {
		t.Fatalf("stat workspace backup: %v", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		t.Fatalf("workspace backup is not a nonempty regular file: mode=%v size=%d", info.Mode(), info.Size())
	}
}
