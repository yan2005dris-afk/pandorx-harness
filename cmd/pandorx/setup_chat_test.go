package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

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

// TestConversationKeepsTaskAndLineageIdentity proves that the TUI adapter no
// longer drops the identity of a message: the v2 payload already carries
// task_id/lineage_id, and a stored message is attributable after reopening.
func TestConversationKeepsTaskAndLineageIdentity(t *testing.T) {
	workspace := t.TempDir()
	store := setupConversations{dbPath: filepath.Join(workspace, "pandorx.db"), workspace: workspace}
	ctx := context.Background()

	sessionID, err := store.SessionID(ctx)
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
}
