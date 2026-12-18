package sqlite_test

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func executionRunShape(t *testing.T, db *sqlite.DB) []string {
	t.Helper()
	return queryStrings(t, db, `SELECT 'c:' || name || ' ' || type || ' notnull=' || "notnull" || ' default=' || COALESCE(dflt_value, '') AS item
		FROM pragma_table_info('execution_runs')
		UNION ALL SELECT 'i:' || name FROM pragma_index_list('execution_runs') ORDER BY item`)
}

// TestWorkspaceV18MigratesExecutionRuns upgrades a v18 workspace on a
// temporary database: the migration is additive and idempotent.
func TestWorkspaceV18MigratesExecutionRuns(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "pandorx.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open fresh workspace: %v", err)
	}
	fresh := executionRunShape(t, db)
	if _, err := db.Exec(`DROP TABLE execution_runs;
		UPDATE schema_migrations SET version = 18 WHERE scope = 'workspace'`); err != nil {
		t.Fatalf("seed v18 workspace: %v", err)
	}
	_ = db.Close()

	for _, step := range []string{"migrate", "reopen"} {
		migrated, err := sqlite.Open(dbPath)
		if err != nil {
			t.Fatalf("%s workspace: %v", step, err)
		}
		version, err := migrated.SchemaVersion(context.Background(), sqlite.ScopeWorkspace)
		if err != nil || version != sqlite.WorkspaceSchemaVersion() {
			t.Fatalf("%s schema version = %d (err %v), want %d", step, version, err, sqlite.WorkspaceSchemaVersion())
		}
		if shape := executionRunShape(t, migrated); !reflect.DeepEqual(shape, fresh) {
			t.Fatalf("%s shape differs from fresh: %v (want %v)", step, shape, fresh)
		}
		_ = migrated.Close()
	}
}
