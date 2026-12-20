package sqlite

import (
	"path/filepath"
	"testing"
)

func TestWorkspaceV5MigratesGroupEventsWithoutLosingCursor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workspace.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP INDEX IF EXISTS idx_delegation_group_events_group_cursor; DROP INDEX IF EXISTS idx_delegation_group_events_job_cursor; DROP TABLE delegation_group_events;
		CREATE TABLE delegation_group_events (cursor INTEGER PRIMARY KEY AUTOINCREMENT, group_id TEXT NOT NULL, kind TEXT NOT NULL, job_id TEXT, ticket_id TEXT, state TEXT, lineage_id TEXT, repository TEXT, pr_number INTEGER, pr_sha TEXT, pr_url TEXT, created_at TIMESTAMP NOT NULL);
		INSERT INTO delegation_group_events(cursor,group_id,kind,job_id,state,created_at) VALUES (41,'g','job_state','j','running','2026-01-01T00:00:00Z');
		UPDATE schema_migrations SET version=4 WHERE scope='workspace';`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var cursor int64
	var groupID, state string
	var fromState, actor, cause any
	var generation any
	if err := db.QueryRow(`SELECT cursor,group_id,state,from_state,actor,cause_code,lease_generation FROM delegation_group_events WHERE job_id='j'`).Scan(&cursor, &groupID, &state, &fromState, &actor, &cause, &generation); err != nil {
		t.Fatal(err)
	}
	if cursor != 41 || groupID != "g" || state != "running" || fromState != nil || actor != nil || cause != nil || generation != nil {
		t.Fatalf("legacy event changed: %d %q %q %v %v %v %v", cursor, groupID, state, fromState, actor, cause, generation)
	}
	var triggers int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name='trg_delegation_group_job_state'`).Scan(&triggers); err != nil {
		t.Fatal(err)
	}
	if triggers != 0 {
		t.Fatalf("legacy state trigger count=%d, want 0 after explicit writer migration", triggers)
	}
	var version int
	if err := db.QueryRow(`SELECT version FROM schema_migrations WHERE scope='workspace'`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != WorkspaceSchemaVersion() {
		t.Fatalf("schema version=%d, want %d", version, WorkspaceSchemaVersion())
	}
}
