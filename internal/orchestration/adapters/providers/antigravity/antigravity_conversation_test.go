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

// TestCompleteReplaysTheHistory pins the transcript fallback for requests
// that do not carry a native agy session ID.
func TestCompleteReplaysTheHistory(t *testing.T) {
	stdinLog := filepath.Join(t.TempDir(), "stdin")
	bin := fakeAgy(t, `printf 'hello world\n'`)
	p := NewWithBinary(bin)
	p.ExtraEnv = []string{"AGY_STDIN_LOG=" + stdinLog}

	if _, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Model:  "gemini",
		Prompt: "y ahora qué?",
		History: []run_flow.Turn{
			{Role: "user", Content: "hola"},
			{Role: "assistant", Content: "buenas"},
		},
	}); err != nil {
		t.Fatalf("Complete: %v", err)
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
	prompt := message.Message.Content
	for _, want := range []string{"hola", "buenas", "y ahora qué?"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the prompt does not carry %q:\n%s", want, prompt)
		}
	}
}

// TestCompleteWithoutHistoryKeepsThePrompt pins that a turn with no
// history is the plain prompt: nothing is prepended for nothing.
func TestCompleteWithoutHistoryKeepsThePrompt(t *testing.T) {
	stdinLog := filepath.Join(t.TempDir(), "stdin")
	bin := fakeAgy(t, `printf 'hello world\n'`)
	p := NewWithBinary(bin)
	p.ExtraEnv = []string{"AGY_STDIN_LOG=" + stdinLog}

	if _, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Model: "gemini", Prompt: "solo esto",
	}); err != nil {
		t.Fatalf("Complete: %v", err)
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
	if strings.Contains(message.Message.Content, "Conversación previa") {
		t.Errorf("the prompt grew a transcript it does not need:\n%s", message.Message.Content)
	}
}

// TestProviderReadsWorkspace pins the capability the harness reports to the
// orchestrator: agy runs with the project at hand.
func TestProviderReadsWorkspace(t *testing.T) {
	if !New().ReadsWorkspace() {
		t.Fatal("agy reads the workspace: it runs with the project at hand")
	}
}
