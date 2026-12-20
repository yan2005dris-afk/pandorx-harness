//go:build linux || darwin

package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	pddsqlite "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// TestRunsAuthorizeOverIPC is WU3: the broker authorizes and dispatches a run
// through the existing delegation use case, a replay returns the same run, and
// an unapproved task, a delegated role or invalid params never start one.
func TestRunsAuthorizeOverIPC(t *testing.T) {
	globalHome(t)
	workspace := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	store := pddsqlite.NewBoardStoreSQLite(db)
	for _, task := range []board.Task{
		{Slug: "run-flow", Title: "Correr el flujo", Status: board.TaskStatusProgress, PlanMarkdown: "# Plan"},
		{Slug: "blocked-flow", Title: "Sin aprobar", Status: board.TaskStatusPlan, PlanMarkdown: "# Plan"},
	} {
		if _, err := store.UpsertTask(context.Background(), task); err != nil {
			_ = db.Close()
			t.Fatalf("seed %s: %v", task.Slug, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PANDORX_DELEGATED_ROLE", "")
	delegateTestCatalog(t)
	if _, err := executeCapability(t, "delegation", "allow", "--global", "--reason", "the test authorizes it"); err != nil {
		t.Fatalf("allow delegation: %v", err)
	}
	t.Setenv("PANDORX_NO_AUTOSTART", "1")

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
	errorCode := func(response map[string]any) any {
		t.Helper()
		failure, _ := response["error"].(map[string]any)
		data, _ := failure["data"].(map[string]any)
		body, _ := data["error"].(map[string]any)
		return body["code"]
	}

	first, ok := call("authorize-1", "runs/authorize", "runs_authorize", map[string]any{
		"task_slug": "run-flow", "role": "implementer", "task": "do the work", "command_id": "cmd-1",
	})["result"].(map[string]any)
	if !ok || first["schema"] != "pandorx.studio.run/v1" || first["state"] != "dispatched" {
		t.Fatalf("runs/authorize = %v, want the dispatched run", first)
	}
	if task, _ := first["task"].(map[string]any); task["slug"] != "run-flow" || task["status"] != "progress" {
		t.Fatalf("runs/authorize task = %v", first["task"])
	}
	replay, ok := call("authorize-2", "runs/authorize", "runs_authorize", map[string]any{
		"task_slug": "run-flow", "role": "implementer", "task": "do the work", "command_id": "cmd-1",
	})["result"].(map[string]any)
	if !ok || replay["id"] != first["id"] {
		t.Fatalf("replayed runs/authorize = %v, want run %v", replay, first["id"])
	}

	for _, test := range []struct {
		id     string
		params map[string]any
		want   string
	}{
		{"missing-role", map[string]any{"task_slug": "run-flow"}, "invalid_params"},
		{"unknown-task", map[string]any{"task_slug": "nope", "role": "implementer"}, "task_not_found"},
		{"not-approved", map[string]any{"task_slug": "blocked-flow", "role": "implementer"}, "invalid_state"},
	} {
		if got := errorCode(call(test.id, "runs/authorize", "runs_authorize", test.params)); got != test.want {
			t.Fatalf("%s error = %v, want %s", test.id, got, test.want)
		}
	}

	t.Setenv("PANDORX_DELEGATED_ROLE", "implementer")
	if got := errorCode(call("delegated-role", "runs/authorize", "runs_authorize", map[string]any{"task_slug": "run-flow", "role": "reviewer"})); got != "unauthorized" {
		t.Fatalf("delegated runs/authorize error = %v, want unauthorized", got)
	}
}
