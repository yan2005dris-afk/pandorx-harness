package sqlite

import (
	"path/filepath"
	"testing"
	"time"
)

func TestWorkspaceSchemaIncludesPhoenixSpansAndPDDTables(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "pandorx.db")
	db, err := Open(dbPath, ScopeWorkspace)
	if err != nil {
		t.Fatalf("Open workspace DB: %v", err)
	}
	defer db.Close()

	now := time.Now().UTC()

	// Verify agent_spans insert and query
	if _, err := db.Exec(`
		INSERT INTO agent_spans (trace_id, span_id, parent_span_id, span_kind, name, status, summary, started_at, duration_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"trace-1", "span-1", "", "AGENT", "implementer:subtask-1", "OK", "implemented S1", now, 42,
	); err != nil {
		t.Fatalf("insert agent_spans: %v", err)
	}

	// Verify tasks + subtasks FK and ON DELETE CASCADE
	if _, err := db.Exec(`
		INSERT INTO tasks (id, slug, title, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		"task-1", "phoenix-test", "Phoenix Test", "progress", now, now,
	); err != nil {
		t.Fatalf("insert tasks: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO subtasks (id, task_id, seq, title, role, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		"sub-1", "task-1", 1, "Add migration", "implementer", "done", now, now,
	); err != nil {
		t.Fatalf("insert subtasks: %v", err)
	}

	if _, err := db.Exec(`DELETE FROM tasks WHERE id = ?`, "task-1"); err != nil {
		t.Fatalf("delete task: %v", err)
	}

	var remaining int
	if err := db.QueryRow(`SELECT COUNT(*) FROM subtasks WHERE task_id = ?`, "task-1").Scan(&remaining); err != nil {
		t.Fatalf("count subtasks: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("expected ON DELETE CASCADE to remove subtasks, got %d remaining", remaining)
	}
}
