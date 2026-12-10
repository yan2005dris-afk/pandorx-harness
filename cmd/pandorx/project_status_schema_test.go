package main

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// A project database created before group_id existed broke `status` with
// "no such column: group_id": the read-only open never migrates.
func TestProjectStatusDBUpgradesAnOlderSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pandorx.db")
	current, err := sqlite.Open(path, sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	_ = current.Close()
	// Roll the job table back to its shape before #468 added group_id.
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`DROP TRIGGER IF EXISTS trg_delegation_group_job_insert`,
		`DROP TRIGGER IF EXISTS trg_delegation_group_job_state`,
		`DROP INDEX IF EXISTS idx_delegation_jobs_group_seq`,
		`ALTER TABLE delegation_jobs DROP COLUMN group_id`,
	} {
		if _, err := old.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if _, err := old.Exec(`SELECT group_id FROM delegation_jobs LIMIT 0`); err == nil {
		t.Fatal("setup: group_id should be gone")
	}
	_ = old.Close()

	db, err := openProjectStatusDB(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	if _, err := db.DB.Exec(`SELECT group_id FROM delegation_jobs LIMIT 0`); err != nil {
		t.Fatalf("schema not upgraded: %v", err)
	}
	if _, err := db.DB.Exec(`CREATE TABLE should_fail (x INT)`); err == nil {
		t.Fatal("the status connection must stay read-only")
	}
}
