package sqlite_test

import (
	"context"
	"database/sql"
	"reflect"
	"sort"
	"strings"
	"testing"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// TestMigratedSchemaMatchesFreshSchema is S6.2/S6.6: a database upgraded from
// the pre-hardening schema has the same effective columns and indexes as a new
// one, keeps its rows, and can be opened again.
func TestMigratedSchemaMatchesFreshSchema(t *testing.T) {
	freshPath := newTestDBPath(t)
	fresh, err := platsqlite.Open(freshPath)
	if err != nil {
		t.Fatal(err)
	}
	freshColumns, freshIndexes := schemaShape(t, fresh)
	freshAttemptColumns := columnNamesForTable(t, fresh.DB, "delegation_attempts")
	freshAttemptIndexes := indexNamesForTable(t, fresh, "delegation_attempts")
	freshDecisionColumns := columnNamesForTable(t, fresh.DB, "delegation_child_decisions")
	if err := fresh.Close(); err != nil {
		t.Fatal(err)
	}

	legacyPath := newTestDBPath(t)
	legacy, err := platsqlite.Open(legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(legacy.DB)
	enqueueJob(t, repo, "job-preserved")
	for _, stmt := range []string{
		"DROP INDEX idx_delegation_jobs_state_priority_seq",
		"ALTER TABLE delegation_jobs DROP COLUMN priority",
		"ALTER TABLE delegation_jobs DROP COLUMN required_capabilities",
		"DROP INDEX idx_delegation_jobs_idempotency_unique",
		"DROP INDEX idx_delegation_jobs_request_hash",
		"ALTER TABLE delegation_jobs DROP COLUMN request_hash",
		"ALTER TABLE delegation_jobs DROP COLUMN lease_generation",
		"ALTER TABLE delegation_jobs DROP COLUMN queued_at",
		"ALTER TABLE delegation_jobs DROP COLUMN started_at",
		"ALTER TABLE delegation_jobs DROP COLUMN heartbeat_at",
		"ALTER TABLE delegation_jobs DROP COLUMN execution_timeout_ms",
		"DROP TABLE delegation_attempts",
		"DROP TABLE delegation_child_decisions",
		`CREATE TABLE delegation_child_decisions (batch_id TEXT PRIMARY KEY, parent_job_id TEXT NOT NULL, parent_step_id TEXT NOT NULL, decision TEXT NOT NULL, decided_at TIMESTAMP NOT NULL, UNIQUE (parent_job_id, parent_step_id))`,
		"UPDATE schema_migrations SET version = 6 WHERE scope = 'workspace'",
	} {
		if _, err := legacy.DB.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	migrated, err := platsqlite.Open(legacyPath)
	if err != nil {
		t.Fatalf("migrate legacy database: %v", err)
	}
	gotColumns, gotIndexes := schemaShape(t, migrated)
	if !reflect.DeepEqual(gotColumns, freshColumns) {
		t.Fatalf("columns after migration = %v, want %v", gotColumns, freshColumns)
	}
	if !reflect.DeepEqual(gotIndexes, freshIndexes) {
		t.Fatalf("indexes after migration = %v, want %v", gotIndexes, freshIndexes)
	}
	gotAttemptColumns := columnNamesForTable(t, migrated.DB, "delegation_attempts")
	gotAttemptIndexes := indexNamesForTable(t, migrated, "delegation_attempts")
	if !reflect.DeepEqual(gotAttemptColumns, freshAttemptColumns) {
		t.Fatalf("attempt columns after migration = %v, want %v", gotAttemptColumns, freshAttemptColumns)
	}
	if !reflect.DeepEqual(gotAttemptIndexes, freshAttemptIndexes) {
		t.Fatalf("attempt indexes after migration = %v, want %v", gotAttemptIndexes, freshAttemptIndexes)
	}
	if got := columnNamesForTable(t, migrated.DB, "delegation_child_decisions"); !reflect.DeepEqual(got, freshDecisionColumns) {
		t.Fatalf("child decision columns after migration = %v, want %v", got, freshDecisionColumns)
	}
	preserved, err := projectsqlite.NewDelegateJobRepositorySQLite(migrated.DB).Get(context.Background(), "job-preserved")
	if err != nil || preserved.ID != "job-preserved" {
		t.Fatalf("row was not preserved: %+v, %v", preserved, err)
	}
	if err := migrated.Close(); err != nil {
		t.Fatal(err)
	}

	// Running the migration again is a no-op.
	again, err := platsqlite.Open(legacyPath)
	if err != nil {
		t.Fatalf("reopen migrated database: %v", err)
	}
	defer again.Close()
	if got := indexNames(t, again); !reflect.DeepEqual(got, freshIndexes) {
		t.Fatalf("indexes after a second migration = %v, want %v", got, freshIndexes)
	}
}

func schemaShape(t *testing.T, db *platsqlite.DB) (columns, indexes []string) {
	t.Helper()
	return columnNames(t, db.DB), indexNames(t, db)
}

func columnNames(t *testing.T, db *sql.DB) []string {
	t.Helper()
	return columnNamesForTable(t, db, "delegation_jobs")
}

func columnNamesForTable(t *testing.T, db *sql.DB, table string) []string {
	t.Helper()
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var dflt *string
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	sort.Strings(names)
	return names
}

func indexNames(t *testing.T, db *platsqlite.DB) []string {
	t.Helper()
	return indexNamesForTable(t, db, "delegation_jobs")
}

func indexNamesForTable(t *testing.T, db *platsqlite.DB, table string) []string {
	t.Helper()
	rows, err := db.DB.Query("PRAGMA index_list(" + table + ")")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var seq, unique, partial int
		var name, origin string
		if err := rows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(name, "sqlite_autoindex") {
			continue
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	sort.Strings(names)
	return names
}
