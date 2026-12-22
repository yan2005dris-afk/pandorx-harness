//go:build linux || darwin

package ipc

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/pdd"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

// TestStudioBoardMutationsOverIPC is WU8a: Studio creates and moves tasks
// through the broker, which owns the database and answers the A46 projection;
// a missing task and a moved revision are typed errors.
func TestStudioBoardMutationsOverIPC(t *testing.T) {
	workspace := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	db, err := sqlite.Open(dbPath, sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pdd.NewBoardStoreSQLite(db).UpsertTask(context.Background(), pdd.Task{Slug: "existing", Title: "Ya existe"}); err != nil {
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
	errorCode := func(response map[string]any) string {
		t.Helper()
		failure, _ := response["error"].(map[string]any)
		data, _ := failure["data"].(map[string]any)
		body, _ := data["error"].(map[string]any)
		code, _ := body["code"].(string)
		return code
	}

	created := call("create-1", "tasks/create", "tasks_create", map[string]any{"task_slug": "new-flow", "title": "Nuevo flujo"})
	detail, ok := created["result"].(map[string]any)
	if !ok || detail["schema"] != "pandorx.studio.task/v1" || detail["slug"] != "new-flow" || detail["status"] != "plan" || detail["revision"] != float64(1) {
		t.Fatalf("tasks/create = %v, want the plan projection at revision 1", created)
	}

	listed := call("list-1", "tasks/list", "tasks_list", nil)["result"].(map[string]any)
	seen := false
	for _, entry := range listed["tasks"].([]any) {
		if entry.(map[string]any)["slug"] == "new-flow" {
			seen = true
		}
	}
	if !seen {
		t.Fatalf("tasks/list after create = %v, want new-flow", listed)
	}

	moved := call("move-1", "tasks/move", "tasks_move", map[string]any{"task_slug": "new-flow", "status": "review", "expected_revision": 1})
	movedDetail, ok := moved["result"].(map[string]any)
	if !ok || movedDetail["status"] != "review" || movedDetail["revision"] != float64(2) {
		t.Fatalf("tasks/move = %v, want review at revision 2", moved)
	}

	if code := errorCode(call("move-stale", "tasks/move", "tasks_move", map[string]any{"task_slug": "new-flow", "status": "done", "expected_revision": 1})); code != "stale_version" {
		t.Fatalf("stale move error = %q, want stale_version", code)
	}
	if code := errorCode(call("move-missing", "tasks/move", "tasks_move", map[string]any{"task_slug": "nope", "status": "done"})); code != "task_not_found" {
		t.Fatalf("missing move error = %q, want task_not_found", code)
	}
	if code := errorCode(call("create-invalid", "tasks/create", "tasks_create", map[string]any{"task_slug": "no-title"})); code != "invalid_params" {
		t.Fatalf("invalid create error = %q, want invalid_params", code)
	}
}
