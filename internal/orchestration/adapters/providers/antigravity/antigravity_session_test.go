package antigravity

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// TestCompleteResumesConversationWithoutReplayingHistory verifies that the
// existing agy session is resumed without sending its turns a second time.
func TestCompleteResumesConversationWithoutReplayingHistory(t *testing.T) {
	argsLog := filepath.Join(t.TempDir(), "args")
	stdinLog := filepath.Join(t.TempDir(), "stdin")
	bin := fakeAgy(t, `printf '%s\n' '{"conversation_id":"conv-next","status":"SUCCESS","response":"hello world","usage":{"input_tokens":2,"output_tokens":2}}'`)
	p := NewWithBinary(bin)
	p.ExtraEnv = []string{"AGY_ARGS_LOG=" + argsLog, "AGY_STDIN_LOG=" + stdinLog}

	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Model:     "gemini",
		Prompt:    "new question",
		SessionID: "conv-previous",
		History: []run_flow.Turn{
			{Role: "user", Content: "old question"},
			{Role: "assistant", Content: "old answer"},
		},
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.SessionID != "conv-next" {
		t.Fatalf("SessionID = %q, want conv-next", resp.SessionID)
	}
	if !resp.SessionResumed {
		t.Fatal("SessionResumed = false, want resumed conversation")
	}

	args, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatal(err)
	}
	gotArgs := strings.Split(strings.TrimSpace(string(args)), "\n")
	if !hasArgumentPair(gotArgs, "--conversation", "conv-previous") {
		t.Fatalf("args = %#v, want --conversation conv-previous", gotArgs)
	}
	stdin, err := os.ReadFile(stdinLog)
	if err != nil {
		t.Fatal(err)
	}
	var message struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal(stdin, &message); err != nil {
		t.Fatalf("decode stdin message: %v", err)
	}
	if message.Message.Content != "new question" {
		t.Fatalf("resumed prompt = %q, want only current turn", message.Message.Content)
	}
}

func TestCompleteReturnsConversationIDForNewSession(t *testing.T) {
	bin := fakeAgy(t, `printf '%s\n' '{"conversation_id":"conv-new","status":"SUCCESS","response":"hello","usage":{"input_tokens":1,"output_tokens":1}}'`)
	resp, err := NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Model: "gemini", Prompt: "say hi",
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.SessionID != "conv-new" || resp.SessionResumed {
		t.Fatalf("session = (%q, resumed=%v), want (conv-new, false)", resp.SessionID, resp.SessionResumed)
	}
}
