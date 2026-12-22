//go:build linux || darwin

package ipc

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/chat"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"github.com/yan2005dris-afk/pandorx/internal/pdd"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

// TestStudioReadsOverIPC is WU2: the broker projects the board, the run and the conversation into the A46
// contracts and a missing task is a typed error, without Studio touching
// SQLite.
func TestStudioReadsOverIPC(t *testing.T) {
	workspace := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	db, err := sqlite.Open(dbPath, sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pdd.NewBoardStoreSQLite(db).UpsertTask(context.Background(), pdd.Task{
		Slug: "read-flow", Title: "Leer el flujo", Status: pdd.TaskStatusProgress, PlanMarkdown: "# Plan",
	}); err != nil {
		t.Fatalf("seed task: %v", err)
	}
	run := &jobs.ExecutionRun{
		ID:             "run_0123456789abcdef0123456789abcdef",
		Task:           jobs.FrozenTask{Slug: "read-flow", Representation: jobs.TaskRepresentationSQLite, Revision: 3, Status: "progress", PlanHash: "sha256:plan"},
		Authorization:  jobs.Authorization{Basis: jobs.AuthorizationBasisApproval, ApprovalID: "apr_1", Scope: "project", Source: "human", Reason: "approved"},
		IdempotencyKey: "key-1", RequestHash: "sha256:request",
	}
	if _, _, err := jobs.NewExecutionRunRepositorySQLite(db.DB).Create(context.Background(), run); err != nil {
		t.Fatalf("seed run: %v", err)
	}
	chatRepo := chat.NewChatRepositorySQLite(db)
	if err := chatRepo.EnsureSession(context.Background(), &chat.ChatSession{ID: "cs_read", WorkspaceDir: "/w"}); err != nil {
		t.Fatal(err)
	}
	if err := chatRepo.SaveMessage(context.Background(), &chat.ChatMessage{ID: "cm_read", SessionID: "cs_read", Role: chat.ChatRoleUser, Content: "hola", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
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

	runRead, ok := call("read-run", "runs/show", "runs_show", map[string]any{"run_id": run.ID})["result"].(map[string]any)
	if !ok || runRead["schema"] != "pandorx.studio.run/v1" || runRead["id"] != run.ID || runRead["state"] != "authorized" {
		t.Fatalf("runs/show = %v, want the run projection", runRead)
	}
	if _, leaked := runRead["idempotency_key"]; leaked {
		t.Fatalf("runs/show leaked the idempotency key: %v", runRead)
	}
	conversation, ok := call("read-conversation", "conversation/show", "conversation_show", map[string]any{"conversation_id": "cs_read"})["result"].(map[string]any)
	if !ok || conversation["schema"] != "pandorx.studio.conversation/v1" || conversation["id"] != "cs_read" {
		t.Fatalf("conversation/show = %v, want the conversation projection", conversation)
	}
	if messages, _ := conversation["messages"].([]any); len(messages) != 1 || messages[0].(map[string]any)["content"] != "hola" {
		t.Fatalf("conversation messages = %v", conversation["messages"])
	}
	if _, leaked := conversation["workspace_dir"]; leaked {
		t.Fatalf("conversation/show leaked the workspace path: %v", conversation)
	}
	conversationsResponse := call("read-conversations", "conversations/list", "conversations_list", nil)
	conversations, ok := conversationsResponse["result"].(map[string]any)
	if !ok || conversations["schema"] != "pandorx.studio.conversation_list/v1" {
		t.Fatalf("conversations/list = %v, want the versioned envelope", conversationsResponse)
	}
	entries, _ := conversations["conversations"].([]any)
	if len(entries) != 1 {
		t.Fatalf("conversations = %v, want one", entries)
	}
	if entry := entries[0].(map[string]any); entry["id"] != "cs_read" || entry["schema"] != "pandorx.studio.conversation_summary/v1" || entry["message_count"] != float64(1) {
		t.Fatalf("conversation summary = %v", entry)
	}
	if _, leaked := entries[0].(map[string]any)["workspace_dir"]; leaked {
		t.Fatalf("conversations/list leaked the workspace path: %v", entries[0])
	}

	for _, tc := range []struct{ id, method, kind, key, want string }{
		{"read-missing", "tasks/show", "tasks_show", "task_slug", "task_not_found"},
		{"read-run-missing", "runs/show", "runs_show", "run_id", "run_not_found"},
		{"read-conversation-missing", "conversation/show", "conversation_show", "conversation_id", "conversation_not_found"},
	} {
		response := call(tc.id, tc.method, tc.kind, map[string]any{tc.key: "nope"})
		missing, _ := response["error"].(map[string]any)
		data, _ := missing["data"].(map[string]any)
		errorBody, _ := data["error"].(map[string]any)
		if errorBody["code"] != tc.want {
			t.Fatalf("%s error = %v, want %s", tc.method, missing, tc.want)
		}
	}
}
