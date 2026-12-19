package sqlite_test

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// TestWorkspaceV21MigratesExecutionBudgetColumns upgrades a v21 workspace that
// holds a queued Job: the three budget columns are added with their zero
// default, the row is preserved, the shape equals a fresh workspace, and a
// second open is a no-op.
func TestWorkspaceV21MigratesExecutionBudgetColumns(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "pandorx.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open fresh workspace: %v", err)
	}
	fresh := delegationJobsShape(t, db)
	if _, err := db.Exec(`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, budget_lines, execution_timeout_ms, created_at)
		VALUES ('legacy-budget', 1, 'implementer', 'mock', 'test', 'legacy work', 40, 60000, CURRENT_TIMESTAMP)`); err != nil {
		t.Fatalf("seed legacy job: %v", err)
	}
	for _, stmt := range []string{
		`ALTER TABLE delegation_jobs DROP COLUMN max_tokens`,
		`ALTER TABLE delegation_jobs DROP COLUMN max_cost_usd`,
		`ALTER TABLE delegation_jobs DROP COLUMN max_turns`,
		`UPDATE schema_migrations SET version = 21 WHERE scope = 'workspace'`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed v21 workspace: %s: %v", stmt, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v21 workspace: %v", err)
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
		var task string
		var budgetLines, maxTokens, maxTurns int
		var timeoutMS int64
		var maxCost float64
		if err := migrated.QueryRow(`SELECT task, budget_lines, execution_timeout_ms, max_tokens, max_cost_usd, max_turns
			FROM delegation_jobs WHERE id = 'legacy-budget'`).Scan(&task, &budgetLines, &timeoutMS, &maxTokens, &maxCost, &maxTurns); err != nil {
			t.Fatalf("%s read preserved job: %v", step, err)
		}
		if task != "legacy work" || budgetLines != 40 || timeoutMS != 60000 || maxTokens != 0 || maxCost != 0 || maxTurns != 0 {
			t.Fatalf("%s preserved job = %q/%d/%d/%d/%v/%d", step, task, budgetLines, timeoutMS, maxTokens, maxCost, maxTurns)
		}
		_ = migrated.Close()
	}
}
