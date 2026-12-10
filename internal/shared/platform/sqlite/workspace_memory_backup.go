package sqlite

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// backupWorkspaceMemoryDatabase creates a VACUUM snapshot before a workspace
// schema migration. Backups live beside the database because OpenWithConfig
// receives a database path, not the repository root.
func (db *DB) backupWorkspaceMemoryDatabase() (string, error) {
	if db.path == "" || db.path == ":memory:" {
		return "", nil
	}
	backupDir := filepath.Join(filepath.Dir(db.path), "backups")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return "", fmt.Errorf("create backup directory: %w", err)
	}
	name := "pandorx-memory-" + time.Now().UTC().Format("20060102T150405.000000000Z") + ".db"
	backupPath := filepath.Join(backupDir, name)
	quoted := strings.ReplaceAll(filepath.ToSlash(backupPath), "'", "''")
	if _, err := db.ExecContext(context.Background(), "VACUUM INTO '"+quoted+"'"); err != nil {
		return "", fmt.Errorf("VACUUM INTO %q: %w", backupPath, err)
	}
	return backupPath, nil
}
