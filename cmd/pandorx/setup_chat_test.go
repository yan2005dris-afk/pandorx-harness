package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/tui"
)

// TestCapabilitySentenceTellsWhatTheProviderCanDo pins the sentence the
// orchestrator reads about its own capabilities.
//
// A provider that cannot read the project must not be left to answer from
// what it assumes the documentation says: that is how the orchestrator ended
// up explaining the roles of a project it had never read.
func TestCapabilitySentenceTellsWhatTheProviderCanDo(t *testing.T) {
	withWorkspace := capabilitySentence("base", true)
	if !strings.Contains(withWorkspace, "lee la documentación") {
		t.Errorf("the sentence does not tell the model it can read the project: %q", withWorkspace)
	}
	if !strings.Contains(withWorkspace, "base") {
		t.Errorf("the sentence dropped the prompt: %q", withWorkspace)
	}

	withoutWorkspace := capabilitySentence("base", false)
	if !strings.Contains(withoutWorkspace, "no puede leer los archivos") {
		t.Errorf("the sentence does not tell the model it cannot read the project: %q", withoutWorkspace)
	}
	if strings.Contains(withoutWorkspace, "lee la documentación") {
		t.Errorf("the sentence promises the documentation to a provider that cannot read it: %q", withoutWorkspace)
	}
}

// TestConversationKeepsTaskAndLineageIdentity proves that the TUI adapter
// persists the identity of a conversation: the v3 payload carries
// task_id/lineage_id, and a stored message is attributable after reopening.
func TestConversationKeepsTaskAndLineageIdentity(t *testing.T) {
	workspace := t.TempDir()
	store := setupConversations{dbPath: filepath.Join(workspace, "pandorx.db"), workspace: workspace}
	ctx := context.Background()

	scope := tui.ConversationScope{TaskID: "task-1", LineageID: "lin-1"}
	sessionID, err := store.SessionID(ctx, scope)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	if err := store.SaveMessage(ctx, sessionID, tui.ChatMessage{
		Role: "assistant", Content: "plan listo", TaskID: "task-1", LineageID: "lin-1",
	}, tui.TurnProvenance{}); err != nil {
		t.Fatalf("save message: %v", err)
	}

	messages, err := store.Messages(ctx, sessionID)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(messages) != 1 {
		t.Fatalf("the conversation holds %d messages, want 1", len(messages))
	}
	if messages[0].TaskID != "task-1" || messages[0].LineageID != "lin-1" {
		t.Fatalf("identity = %q/%q, want task-1/lin-1", messages[0].TaskID, messages[0].LineageID)
	}

	scopes, err := store.Scopes(ctx)
	if err != nil {
		t.Fatalf("scopes: %v", err)
	}
	want := tui.StoredConversation{Scope: scope, SessionID: sessionID}
	if len(scopes) != 1 || scopes[0] != want {
		t.Fatalf("stored scopes = %#v, want %#v", scopes, want)
	}
}

// TestConversationExposesTurnIdentity proves the chat adapter projects what
// the store persisted: id, order, role (a system turn stays system) and the
// formal marker.
func TestConversationExposesTurnIdentity(t *testing.T) {
	workspace := t.TempDir()
	store := setupConversations{dbPath: filepath.Join(workspace, "pandorx.db"), workspace: workspace}
	ctx := context.Background()
	sessionID, err := store.SessionID(ctx, tui.ConversationScope{})
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	for _, msg := range []tui.ChatMessage{
		{Role: "user", Content: "requerimiento", Formal: true},
		{Role: "system", Content: "reglas"},
	} {
		if err := store.SaveMessage(ctx, sessionID, msg, tui.TurnProvenance{}); err != nil {
			t.Fatalf("save %q: %v", msg.Content, err)
		}
	}
	messages, err := store.Messages(ctx, sessionID)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(messages) != 2 {
		t.Fatalf("messages = %#v", messages)
	}
	if messages[0].ID == "" || messages[0].Sequence != 1 || !messages[0].Formal {
		t.Fatalf("the formal turn lost its identity: %#v", messages[0])
	}
	if messages[1].Role != "system" || messages[1].Sequence != 2 {
		t.Fatalf("the system turn was rewritten: %#v", messages[1])
	}
}

// TestConversationIdentityIsStableAndScoped pins ADR 0041 D1/D2 in the adapter.
func TestConversationIdentityIsStableAndScoped(t *testing.T) {
	workspace := t.TempDir()
	store := setupConversations{dbPath: filepath.Join(workspace, "pandorx.db"), workspace: workspace}
	ctx := context.Background()

	general, err := store.SessionID(ctx, tui.ConversationScope{})
	if err != nil {
		t.Fatalf("general session: %v", err)
	}
	if general != workspaceChatSessionID(workspace) {
		t.Fatalf("the general thread is %q, want the historical workspace id %q", general, workspaceChatSessionID(workspace))
	}
	task, err := store.SessionID(ctx, tui.ConversationScope{TaskID: "task-a"})
	if err != nil {
		t.Fatalf("task session: %v", err)
	}
	if task == general {
		t.Fatalf("the task conversation %q collides with the general thread", task)
	}
}

// TestTaskConversationIsIsolatedFromTheGeneralThread proves that a task thread
// and the general thread do not share messages, and that reopening a task
// finds the thread it left.
func TestTaskConversationIsIsolatedFromTheGeneralThread(t *testing.T) {
	workspace := t.TempDir()
	store := setupConversations{dbPath: filepath.Join(workspace, "pandorx.db"), workspace: workspace}
	ctx := context.Background()

	general, err := store.SessionID(ctx, tui.ConversationScope{})
	if err != nil {
		t.Fatalf("general session: %v", err)
	}
	task, err := store.SessionID(ctx, tui.ConversationScope{TaskID: "task-a"})
	if err != nil {
		t.Fatalf("task session: %v", err)
	}
	for session, content := range map[string]string{general: "hilo general", task: "hilo de tarea"} {
		if err := store.SaveMessage(ctx, session, tui.ChatMessage{Role: "user", Content: content}, tui.TurnProvenance{}); err != nil {
			t.Fatalf("save %q: %v", content, err)
		}
	}

	reopenedTask, err := store.SessionID(ctx, tui.ConversationScope{TaskID: "task-a"})
	if err != nil {
		t.Fatalf("reopen task: %v", err)
	}
	if reopenedTask != task {
		t.Fatalf("reopening the task resolved %q, want %q", reopenedTask, task)
	}
	for session, want := range map[string]string{general: "hilo general", reopenedTask: "hilo de tarea"} {
		messages, err := store.Messages(ctx, session)
		if err != nil {
			t.Fatalf("messages of %q: %v", session, err)
		}
		if len(messages) != 1 || messages[0].Content != want {
			t.Fatalf("conversation %q holds %#v, want only %q", session, messages, want)
		}
	}
}

// TestHistoricalMessagesWithoutAttributionStayReadable keeps a message written
// before identity existed readable from the TUI adapter: the task and the
// lineage stay empty instead of being invented (ADR 0041 D3).
func TestHistoricalMessagesWithoutAttributionStayReadable(t *testing.T) {
	workspace := t.TempDir()
	store := setupConversations{dbPath: filepath.Join(workspace, "pandorx.db"), workspace: workspace}
	ctx := context.Background()
	sessionID, err := store.SessionID(ctx, tui.ConversationScope{})
	if err != nil {
		t.Fatalf("session: %v", err)
	}

	// A v1 payload, as a build before identity wrote it.
	sink, err := orchsqlite.Open(store.dbPath)
	if err != nil {
		t.Fatalf("open the store: %v", err)
	}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	payload := `{"schema":"pandorx.chat/v1","id":"cm_legacy","session_id":"` + sessionID + `","role":"user","content":"viejo turno","created_at":"2026-01-02T03:04:05Z"}`
	if _, err := sink.DB().Exec(`INSERT INTO chat_messages (session_id, id, created_at, payload) VALUES (?, ?, ?, ?)`, sessionID, "cm_legacy", at, payload); err != nil {
		_ = sink.Close()
		t.Fatalf("insert the historical message: %v", err)
	}
	if err := sink.Close(); err != nil {
		t.Fatalf("close the store: %v", err)
	}

	messages, err := store.Messages(ctx, sessionID)
	if err != nil {
		t.Fatalf("messages: %v", err)
	}
	if len(messages) != 1 || messages[0].Content != "viejo turno" {
		t.Fatalf("historical messages = %#v, want the stored turn", messages)
	}
	if messages[0].TaskID != "" || messages[0].LineageID != "" {
		t.Fatalf("invented identity %q/%q for a historical message", messages[0].TaskID, messages[0].LineageID)
	}
}
