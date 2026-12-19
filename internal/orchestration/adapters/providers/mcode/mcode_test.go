package mcode_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/mcode"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/testfake"
)

func TestMCodeProvider_NameAndWorkspace(t *testing.T) {
	p := mcode.New()
	if p.Name() != "mcode" {
		t.Fatalf("expected name mcode, got %q", p.Name())
	}
	if !p.ReadsWorkspace() {
		t.Fatalf("expected ReadsWorkspace to be true")
	}
}

func TestMCodeProvider_ForwardsLiveOutput(t *testing.T) {
	bin := testfake.Install(t, t.TempDir(), "mcode", testfake.Spec{
		Stdout: `{"schemaVersion":1,"type":"exec.result","runId":"run123","sessionId":"sess456","status":"succeeded","output":"done"}` + "\n",
		Expect: map[int]string{1: "exec"},
	})
	var live bytes.Buffer
	_, err := mcode.NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Model: "MiniMax-M3", Prompt: "hola", LiveWriter: &live,
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if got := live.String(); got != `{"schemaVersion":1,"type":"exec.result","runId":"run123","sessionId":"sess456","status":"succeeded","output":"done"}`+"\n" {
		t.Fatalf("live output = %q, want raw CLI stdout", got)
	}
}

func TestMCodeProvider_CompleteMockBinary(t *testing.T) {
	tmpDir := t.TempDir()
	// The fake mimics the output of `mcode exec`.
	mockBin := testfake.Install(t, tmpDir, "mcode", testfake.Spec{
		Stdout:   `{"schemaVersion":1,"type":"exec.result","runId":"run123","sessionId":"sess456","status":"succeeded","output":"Hello from mock mcode","usage":{"inputTokens":100,"outputTokens":50,"totalTokens":150}}` + "\n",
		Expect:   map[int]string{1: "exec"},
		Mismatch: "invalid subcommand",
	})

	p := mcode.NewWithBinary(mockBin)
	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Model:  "MiniMax-M3",
		Prompt: "hola",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if resp.Output != "Hello from mock mcode" {
		t.Errorf("expected content 'Hello from mock mcode', got %q", resp.Output)
	}
	if resp.SessionID != "sess456" {
		t.Errorf("expected session id 'sess456', got %q", resp.SessionID)
	}
	if resp.TokensIn != 100 || resp.TokensOut != 50 {
		t.Errorf("unexpected tokens: in=%d, out=%d", resp.TokensIn, resp.TokensOut)
	}
	if resp.CostUSD <= 0 {
		t.Errorf("expected positive cost estimation, got %f", resp.CostUSD)
	}
}

func TestMCodeProvider_TimeoutAndErrors(t *testing.T) {
	tmpDir := t.TempDir()
	mockBin := testfake.Install(t, tmpDir, "mcode-fail", testfake.Spec{
		Stderr:   "fatal authentication error\n",
		ExitCode: 1,
	})

	p := mcode.NewWithBinary(mockBin)
	_, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Prompt: "test",
	})
	if err == nil {
		t.Fatalf("expected error on failed exit, got nil")
	}

	// Timeout test
	sleepBin := testfake.Install(t, tmpDir, "mcode-sleep", testfake.Spec{SleepSeconds: 2})

	pSleep := mcode.NewWithBinary(sleepBin)
	pSleep.Timeout = 100 * time.Millisecond

	ctx := context.Background()
	_, err = pSleep.Complete(ctx, run_flow.ProviderRequest{Prompt: "test"})
	if err == nil {
		t.Fatalf("expected timeout error, got nil")
	}
}

func TestMCodeProvider_CountChangedLines(t *testing.T) {
	p := mcode.New()
	if got := p.CountChangedLines("a\nb", "a\nb"); got != 0 {
		t.Errorf("CountChangedLines identical = %d, want 0", got)
	}
	if got := p.CountChangedLines("a\nb", "a\nb\nc\nd"); got != 2 {
		t.Errorf("CountChangedLines added = %d, want 2", got)
	}
	if got := p.CountChangedLines("alpha\nbeta", "alpha\ngamma"); got != 2 {
		t.Errorf("CountChangedLines same-size edit = %d, want 2", got)
	}
}

// The CLI sees the workspace it was given, not the directory Pandorx happens
// to run in.
func TestMCodeProviderRunsInTheWorkspace(t *testing.T) {
	workspace := t.TempDir()
	bin := testfake.Install(t, t.TempDir(), "mcode", testfake.Spec{StdoutWorkingDir: true})

	resp, err := mcode.NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Model: "MiniMax-M3", Prompt: "hola", WorkspaceDir: workspace,
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if got := strings.TrimSpace(resp.Output); got != workspace {
		t.Fatalf("the CLI ran in %q, want the workspace %q", got, workspace)
	}
}

func TestMCodeProvider_StreamsPromptViaStdinWithoutArgvOverflow(t *testing.T) {
	tmpDir := t.TempDir()
	largePrompt := strings.Repeat("diff --git a/file.go b/file.go\n+line\n", 4000)

	mockBin := testfake.Install(t, tmpDir, "mcode", testfake.Spec{
		RecordStdinTo: filepath.Join(tmpDir, "stdin.txt"),
		RecordArgsTo:  filepath.Join(tmpDir, "args.txt"),
		Stdout:        `{"schemaVersion":1,"type":"exec.result","runId":"run123","sessionId":"sess456","status":"succeeded","output":"Hello from mock mcode","usage":{"inputTokens":100,"outputTokens":50,"totalTokens":150}}` + "\n",
		Expect:        map[int]string{1: "exec"},
	})

	p := mcode.NewWithBinary(mockBin)
	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Model:  "MiniMax-M3",
		Prompt: largePrompt,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if resp.Output != "Hello from mock mcode" {
		t.Errorf("expected content 'Hello from mock mcode', got %q", resp.Output)
	}
	if resp.SessionID != "sess456" {
		t.Errorf("expected session id 'sess456', got %q", resp.SessionID)
	}
	if resp.TokensIn != 100 || resp.TokensOut != 50 {
		t.Errorf("unexpected tokens: in=%d, out=%d", resp.TokensIn, resp.TokensOut)
	}
	if resp.CostUSD <= 0 {
		t.Errorf("expected positive cost estimation, got %f", resp.CostUSD)
	}

	stdinContent, err := os.ReadFile(filepath.Join(tmpDir, "stdin.txt"))
	if err != nil {
		t.Fatalf("failed to read stdin file: %v", err)
	}
	if string(stdinContent) != largePrompt {
		t.Errorf("expected stdin content to match large prompt, got %q", string(stdinContent))
	}

	argsContent, err := os.ReadFile(filepath.Join(tmpDir, "args.txt"))
	if err != nil {
		t.Fatalf("failed to read args file: %v", err)
	}
	if !strings.Contains(string(argsContent), "--input") || !strings.Contains(string(argsContent), "-") || strings.Contains(string(argsContent), "diff --git") {
		t.Errorf("expected args to contain '--input' and '-', but not 'diff --git', got %q", string(argsContent))
	}
}

// TestMCodeProviderMaterializesCapabilityRecords proves the declaration from
// behavior: the CLI adapter renders the resolved records into a config file,
// passes it to mcode, and removes the ephemeral directory (ADR 0044 D6).
func TestMCodeProviderMaterializesCapabilityRecords(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args.txt")
	bin := testfake.Install(t, dir, "mcode-records", testfake.Spec{
		Stdout:       `{"schemaVersion":1,"type":"exec.result","runId":"run","sessionId":"sess","status":"succeeded","output":"done"}` + "\n",
		RecordArgsTo: argsFile,
	})
	workspace := t.TempDir()
	_, err := mcode.NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Model:        "MiniMax-M3",
		Prompt:       "hola",
		WorkspaceDir: workspace,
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
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("read recorded args: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	configPath := ""
	for i, line := range lines {
		if line == "--mcp-config" && i+1 < len(lines) {
			configPath = lines[i+1]
		}
	}
	if configPath == "" {
		t.Fatalf("the adapter did not pass the materialized MCP config: %v", lines)
	}
	if !strings.HasPrefix(configPath, filepath.Join(workspace, ".pandorx", "materialized", "mcode")) {
		t.Errorf("config path %q is not the ephemeral bundle of the workspace", configPath)
	}
	if _, err := os.Stat(filepath.Dir(configPath)); !os.IsNotExist(err) {
		t.Errorf("the ephemeral bundle was not cleaned up: %v", err)
	}
}
