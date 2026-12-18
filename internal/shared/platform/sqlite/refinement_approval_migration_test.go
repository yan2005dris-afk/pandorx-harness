package sqlite_test

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func queryStrings(t *testing.T, db *sqlite.DB, query string) []string {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			t.Fatalf("scan %q: %v", query, err)
		}
		out = append(out, value)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate %q: %v", query, err)
	}
	return out
}

// approvalShape returns the ledger column definitions and index names so a
// fresh and an upgraded workspace can be compared exactly.
func approvalShape(t *testing.T, db *sqlite.DB) (columns, indexes []string) {
	t.Helper()
	columns = queryStrings(t, db, `SELECT name || ' ' || type || ' notnull=' || "notnull" || ' default=' || COALESCE(dflt_value, '')
		FROM pragma_table_info('refinement_approvals') ORDER BY cid`)
	indexes = queryStrings(t, db, `SELECT name FROM pragma_index_list('refinement_approvals') ORDER BY name`)
	return columns, indexes
}

// TestWorkspaceV17MigratesRefinementApprovals upgrades a v17 workspace on a
// temporary database: the DDL migration is additive and idempotent and the
// schema equals a fresh one.
func TestWorkspaceV17MigratesRefinementApprovals(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "pandorx.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open fresh workspace: %v", err)
	}
	freshColumns, freshIndexes := approvalShape(t, db)
	// A v17 workspace did not have the ledger: dropping it reproduces the
	// pre-migration shape while every other table stays.
	if _, err := db.Exec(`DROP TABLE refinement_approvals;
		UPDATE schema_migrations SET version = 17 WHERE scope = 'workspace'`); err != nil {
		t.Fatalf("seed v17 workspace: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v17 workspace: %v", err)
	}

	migrated, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("migrate workspace v17 to v18: %v", err)
	}
	version, err := migrated.SchemaVersion(context.Background(), sqlite.ScopeWorkspace)
	if err != nil || version != sqlite.WorkspaceSchemaVersion() {
		t.Fatalf("workspace schema version = %d (err %v), want %d", version, err, sqlite.WorkspaceSchemaVersion())
	}
	if columns, indexes := approvalShape(t, migrated); !reflect.DeepEqual(columns, freshColumns) || !reflect.DeepEqual(indexes, freshIndexes) {
		t.Fatalf("migrated shape differs from fresh: columns %v, indexes %v", columns, indexes)
	}
	if err := migrated.Close(); err != nil {
		t.Fatalf("close migrated workspace: %v", err)
	}

	// Opening again is a no-op and keeps the same shape.
	again, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen migrated workspace: %v", err)
	}
	defer again.Close()
	if columns, indexes := approvalShape(t, again); !reflect.DeepEqual(columns, freshColumns) || !reflect.DeepEqual(indexes, freshIndexes) {
		t.Fatalf("reopened shape differs from fresh: columns %v, indexes %v", columns, indexes)
	}
}
