package ollama

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/cliexec"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

func TestOllamaProvider_CompleteHTTP(t *testing.T) {
	var receivedPayload chatRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&receivedPayload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		resp := chatResponse{
			Model: "qwen2.5-coder:7b",
			Message: chatMessage{
				Role:    "assistant",
				Content: "Hello from local Ollama!",
			},
			Done:            true,
			PromptEvalCount: 42,
			EvalCount:       12,
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	p := New()
	p.BaseURL = server.URL
	p.Mode = "api" // force API mode

	res, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Prompt: "ping",
		Model:  "qwen2.5-coder:7b",
		History: []run_flow.Turn{
			{Role: "system", Content: "you are a helpful assistant"},
		},
	})
	if err != nil {
		t.Fatalf("Complete failed: %v", err)
	}

	if res.Output != "Hello from local Ollama!" {
		t.Errorf("unexpected output: %q", res.Output)
	}
	if res.TokensIn != 42 || res.TokensOut != 12 {
		t.Errorf("unexpected token counts: in=%d out=%d", res.TokensIn, res.TokensOut)
	}
	if res.CostUSD != 0.0 {
		t.Errorf("unexpected cost: %f", res.CostUSD)
	}
	if len(receivedPayload.Messages) != 2 {
		t.Fatalf("expected 2 messages (system + user), got %d", len(receivedPayload.Messages))
	}
	if receivedPayload.Messages[0].Role != "system" || receivedPayload.Messages[1].Content != "ping" {
		t.Errorf("unexpected messages: %+v", receivedPayload.Messages)
	}
}

func TestOllamaProvider_CompleteAider(t *testing.T) {
	fakeRunner := func(ctx context.Context, spec cliexec.Spec) (cliexec.Result, error) {
		if spec.Bin != "aider" {
			t.Errorf("expected bin 'aider', got %q", spec.Bin)
		}
		if spec.Dir != "/tmp/my-workspace" {
			t.Errorf("expected dir '/tmp/my-workspace', got %q", spec.Dir)
		}
		// Verify aider arguments contain model and message
		var foundModel, foundMsg bool
		for i, arg := range spec.Args {
			if arg == "--model" && i+1 < len(spec.Args) && spec.Args[i+1] == "ollama_chat/qwen2.5-coder:7b" {
				foundModel = true
			}
			if arg == "--message" && i+1 < len(spec.Args) && spec.Args[i+1] == "fix syntax error" {
				foundMsg = true
			}
		}
		if !foundModel {
			t.Errorf("expected --model ollama_chat/qwen2.5-coder:7b in args: %v", spec.Args)
		}
		if !foundMsg {
			t.Errorf("expected --message in args: %v", spec.Args)
		}

		return cliexec.Result{
			Stdout:   "Applied edit to main.go",
			Duration: 50 * time.Millisecond,
		}, nil
	}

	p := New()
	p.Runner = fakeRunner
	p.Mode = "cli" // force CLI mode

	res, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		WorkspaceDir: "/tmp/my-workspace",
		Prompt:       "fix syntax error",
		Model:        "qwen2.5-coder:7b",
	})
	if err != nil {
		t.Fatalf("Complete failed: %v", err)
	}

	if !strings.Contains(res.Output, "Applied edit to main.go") {
		t.Errorf("unexpected output: %q", res.Output)
	}
	if res.CostUSD != 0.0 {
		t.Errorf("cost must be 0 for local aider, got %f", res.CostUSD)
	}
}

// TestOllamaProviderMaterializesCapabilityRecords proves the declaration from
// behavior on the aider path: the resolved records become CLI configuration,
// it exists while the CLI runs, and the ephemeral directory is removed after.
func TestOllamaProviderMaterializesCapabilityRecords(t *testing.T) {
	workspace := t.TempDir()
	var gotArgs []string
	configPath := ""
	p := New()
	p.Mode = "cli"
	p.Runner = func(_ context.Context, spec cliexec.Spec) (cliexec.Result, error) {
		gotArgs = spec.Args
		for i, arg := range spec.Args {
			if arg != "--mcp-config" && arg != "--add-dir" || i+1 >= len(spec.Args) {
				continue
			}
			configPath = spec.Args[i+1]
			if _, err := os.Stat(configPath); err != nil {
				t.Errorf("the materialized path does not exist while the CLI runs: %v", err)
			}
		}
		return cliexec.Result{Stdout: "done"}, nil
	}
	_, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		WorkspaceDir: workspace,
		Prompt:       "edit",
		Model:        "qwen2.5-coder:7b",
		CapabilityRecords: &run_flow.CapabilityRecords{
			MCPServers: []governance.MCPServer{{
				ID:        "pandorx",
				Transport: governance.MCPTransportStdio,
				Command:   []string{"pandorx", "mcp", "stdio"},
			}},
		},
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if configPath == "" {
		t.Fatalf("the adapter did not pass the materialized records: %v", gotArgs)
	}
	if !strings.HasPrefix(configPath, filepath.Join(workspace, ".pandorx", "materialized", "ollama")) {
		t.Errorf("config path %q is not the ephemeral bundle of the workspace", configPath)
	}
	if _, err := os.Stat(filepath.Dir(configPath)); !os.IsNotExist(err) {
		t.Errorf("the ephemeral bundle was not cleaned up: %v", err)
	}
}

// TestOllamaHTTPRejectsCapabilityRecords proves D6 on the path that cannot
// materialize: the request fails with a typed error instead of dropping the
// records silently.
func TestOllamaHTTPRejectsCapabilityRecords(t *testing.T) {
	p := New()
	p.Mode = "api"
	_, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Model:             "qwen2.5-coder:7b",
		Prompt:            "ping",
		CapabilityRecords: &run_flow.CapabilityRecords{},
	})
	var failure *run_flow.ProviderFailure
	if !errors.As(err, &failure) || failure.Code != run_flow.ProviderCapabilityUnavailable {
		t.Fatalf("err = %v, want a %s failure", err, run_flow.ProviderCapabilityUnavailable)
	}
}
