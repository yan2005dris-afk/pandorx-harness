//go:build linux || darwin

package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	pddsqlite "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/sqlite"
	board "github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// TestTaskReadsOverIPC is WU2a: the broker projects the board into the A46
// contracts and a missing task is a typed error, without Studio touching
// SQLite.
func TestTaskReadsOverIPC(t *testing.T) {
	workspace := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pddsqlite.NewBoardStoreSQLite(db).UpsertTask(context.Background(), board.Task{
		Slug: "read-flow", Title: "Leer el flujo", Status: board.TaskStatusProgress, PlanMarkdown: "# Plan",
	}); err != nil {
		t.Fatalf("seed task: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	socketPath := startJobUnixBrokerForTest(t, workspace, dbPath, defaultJobUnixBrokerLimits)
	conn := dialJobUnixBrokerForTest(t, socketPath)
	defer func() { _ = conn.Close() }()
	reader := json.NewDecoder(conn)
	call := func(id, method, kind string, extra map[string]any) map[string]any {
		t.Helper()
		params := map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": kind, "request_id": id}
		for key, value := range extra {
			params[key] = value
		}
		writeJobUnixBrokerRequest(t, conn, id, method, params)
		return readJobUnixBrokerMessage(t, conn, reader)
	}

	listed, ok := call("read-list", "tasks/list", "tasks_list", nil)["result"].(map[string]any)
	if !ok || listed["schema"] != "pandorx.studio.task_list/v1" {
		t.Fatalf("tasks/list = %v, want the versioned envelope", listed)
	}
	tasks, _ := listed["tasks"].([]any)
	if len(tasks) != 1 {
		t.Fatalf("tasks = %v, want one", tasks)
	}
	if summary := tasks[0].(map[string]any); summary["slug"] != "read-flow" || summary["schema"] != "pandorx.studio.task_summary/v1" {
		t.Fatalf("summary = %v", summary)
	}

	detail, ok := call("read-show", "tasks/show", "tasks_show", map[string]any{"task_slug": "read-flow"})["result"].(map[string]any)
	if !ok || detail["schema"] != "pandorx.studio.task/v1" || detail["slug"] != "read-flow" || detail["plan_markdown"] != "# Plan" {
		t.Fatalf("tasks/show = %v, want the task detail", detail)
	}

	missing, _ := call("read-missing", "tasks/show", "tasks_show", map[string]any{"task_slug": "nope"})["error"].(map[string]any)
	data, _ := missing["data"].(map[string]any)
	errorBody, _ := data["error"].(map[string]any)
	if errorBody["code"] != "task_not_found" {
		t.Fatalf("missing task error = %v, want task_not_found", missing)
	}
}
