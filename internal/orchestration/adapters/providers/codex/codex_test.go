package codex_test

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/codex"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/testfake"
)

func TestCodexProvider_NameAndWorkspace(t *testing.T) {
	p := codex.New()
	if p.Name() != "codex" {
		t.Fatalf("expected name codex, got %q", p.Name())
	}
	if !p.ReadsWorkspace() {
		t.Fatalf("expected ReadsWorkspace to be true")
	}
}

func TestCodexProvider_CountChangedLines(t *testing.T) {
	p := codex.New()
	if got := p.CountChangedLines("a\nb", "a\nb"); got != 0 {
		t.Errorf("CountChangedLines identical = %d, want 0", got)
	}
	if got := p.CountChangedLines("a\nb", "a\nb\nc\nd"); got != 2 {
		t.Errorf("CountChangedLines added = %d, want 2", got)
	}
}

func TestCodexProvider_CompleteMockBinary(t *testing.T) {
	tmpDir := t.TempDir()
	mockBin := testfake.Install(t, tmpDir, "codex", testfake.Spec{
		Stdout:   "Hello from mock codex\n",
		Expect:   map[int]string{1: "exec"},
		Mismatch: "invalid subcommand",
	})

	p := codex.NewWithBinary(mockBin)
	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Model:  "gpt-5.5",
		Prompt: "implement task",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if strings.TrimSpace(resp.Output) != "Hello from mock codex" {
		t.Errorf("expected content 'Hello from mock codex', got %q", resp.Output)
	}
}

func TestCodexProvider_ParsesJSONLEventsAndMeasuredZero(t *testing.T) {
	stdout := "{\"type\":\"item.completed\",\"item\":{\"type\":\"agent_message\",\"text\":\"final answer\"}}\n" +
		"{\"type\":\"turn.completed\",\"usage\":{\"input_tokens\":0,\"output_tokens\":9,\"cached_input_tokens\":0,\"cache_write_input_tokens\":0,\"reasoning_output_tokens\":0}}\n"
	bin := testfake.Install(t, t.TempDir(), "codex-json", testfake.Spec{Stdout: stdout})
	resp, err := codex.NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{Model: "gpt-5.5", Prompt: "task"})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Output != "final answer" || resp.TokensIn != 0 || resp.TokensOut != 9 {
		t.Fatalf("response = %+v", resp)
	}
	if resp.TokensInMeasured == nil || !*resp.TokensInMeasured || resp.TokensOutMeasured == nil || !*resp.TokensOutMeasured {
		t.Fatalf("reported zero/counts must be marked measured: %+v", resp)
	}
	if resp.CostMeasured == nil || *resp.CostMeasured {
		t.Fatalf("Codex does not report cost in this event schema: %+v", resp)
	}
}

func TestCodexProviderParsesCapturedJSONLEvents(t *testing.T) {
	fixture, err := os.ReadFile("testdata/captured_events.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	bin := testfake.Install(t, t.TempDir(), "codex-captured", testfake.Spec{Stdout: string(fixture)})
	resp, err := codex.NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{Model: "gpt-5.5", Prompt: "capture"})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Output != "PANDORX_CAPTURE_OK" || resp.TokensIn != 39568 || resp.TokensOut != 10 {
		t.Fatalf("captured response = %+v", resp)
	}
	if resp.TokensInMeasured == nil || !*resp.TokensInMeasured || resp.TokensOutMeasured == nil || !*resp.TokensOutMeasured || resp.CostMeasured == nil || *resp.CostMeasured {
		t.Fatalf("captured metric provenance = %+v", resp)
	}
}

func TestCodexProviderParsesLensFindingsFromCompletedMessage(t *testing.T) {
	finding := `[{"id":"f_0123456789abcdef","location":"main.go:1","severity":"minor","claim":"bug","evidence":"reproduced","evidence_class":"direct","causal_disposition":"introduced"}]`
	stdout := `{"type":"item.completed","item":{"type":"agent_message","text":` + strconv.Quote(finding) + `}}` + "\n" +
		`{"type":"turn.completed","usage":{"input_tokens":3,"output_tokens":2}}` + "\n"
	bin := testfake.Install(t, t.TempDir(), "codex-lens-json", testfake.Spec{Stdout: stdout})
	resp, err := codex.NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Model: "gpt-5.5", Prompt: "review", Lens: orchestration.LensSpecsContract,
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Output != finding || len(resp.Findings) != 1 || resp.Findings[0].ID != "f_0123456789abcdef" {
		t.Fatalf("response = %+v", resp)
	}
}

func TestCodexProvider_CompleteWithSessionResume(t *testing.T) {
	tmpDir := t.TempDir()
	stdinFile := filepath.Join(tmpDir, "stdin.txt")
	// The arguments of the resume are: exec --json --config <policy> --model <model> resume <session>
	// Positions: 1:exec, 2:--json, 3:--config, 4:<policy>, 5:--model, 6:<model>, 7:resume, 8:<session>
	mockBin := testfake.Install(t, tmpDir, "codex-resume", testfake.Spec{
		Stdout:        "Resumed session successfully\n",
		RecordStdinTo: stdinFile,
		Expect:        map[int]string{1: "exec", 2: "--json", 3: "--config", 4: `approval_policy="never"`, 5: "--model", 6: "gpt-6.1-sol", 7: "resume", 8: "sess-12345"},
		Mismatch:      "Expected resume args",
	})

	p := codex.NewWithBinary(mockBin)
	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Model:     "gpt-6.1-sol",
		SessionID: "sess-12345",
		Prompt:    "continue",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if strings.TrimSpace(resp.Output) != "Resumed session successfully" {
		t.Errorf("expected resumed session output, got %q", resp.Output)
	}
	if resp.SessionID != "sess-12345" {
		t.Errorf("expected SessionID sess-12345, got %q", resp.SessionID)
	}
	stdin, err := os.ReadFile(stdinFile)
	if err != nil {
		t.Fatalf("read recorded stdin: %v", err)
	}
	if string(stdin) != "continue" {
		t.Errorf("stdin = %q, want the prompt", stdin)
	}
}

func TestCodexProvider_LensFindings(t *testing.T) {
	tmpDir := t.TempDir()
	mockBin := testfake.Install(t, tmpDir, "codex-lens", testfake.Spec{
		Stdout: `[
  {
    "id": "f_0123456789abcdef",
    "location": "main.go:12",
    "severity": "minor",
    "claim": "Missing error check",
    "evidence": "Error return value ignored",
    "evidence_class": "direct",
    "causal_disposition": "introduced"
  }
]
`,
	})

	p := codex.NewWithBinary(mockBin)
	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Model:  "gpt-5.5",
		Prompt: "check code",
		Lens:   orchestration.LensSpecsContract,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(resp.Findings) != 1 {
		t.Fatalf("expected 1 finding, got %d", len(resp.Findings))
	}
	f := resp.Findings[0]
	if f.ID != "f_0123456789abcdef" || f.Location != "main.go:12" || f.Severity != orchestration.SeverityMinor {
		t.Errorf("unexpected finding content: %+v", f)
	}
}

func TestCodexProvider_ErrorsAndTimeout(t *testing.T) {
	tmpDir := t.TempDir()
	failBin := testfake.Install(t, tmpDir, "codex-fail", testfake.Spec{
		Stderr:   "fatal: command execution failed\n",
		ExitCode: 2,
	})

	pFail := codex.NewWithBinary(failBin)
	_, err := pFail.Complete(context.Background(), run_flow.ProviderRequest{
		Prompt: "test",
	})
	if err == nil {
		t.Fatalf("expected error from fail binary, got nil")
	}
	if !strings.Contains(err.Error(), "command execution failed") {
		t.Errorf("expected stderr message in error, got %v", err)
	}

	// Timeout
	sleepBin := testfake.Install(t, tmpDir, "codex-sleep", testfake.Spec{SleepSeconds: 2})

	pSleep := codex.NewWithBinary(sleepBin)
	pSleep.Timeout = 100 * time.Millisecond
	_, err = pSleep.Complete(context.Background(), run_flow.ProviderRequest{
		Prompt: "test",
	})
	if err == nil {
		t.Fatalf("expected timeout error, got nil")
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Errorf("expected timeout message, got %v", err)
	}
}

func TestCodexProvider_ResolveBinary(t *testing.T) {
	p := codex.NewWithBinary("/non/existent/path/to/codex")
	_, err := p.ResolveBinary()
	if err == nil {
		t.Fatalf("expected error for non-existent pinned binary")
	}
}

// TestCodexProviderMaterializesCapabilityRecords proves the declaration from
// behavior: The CLI adapter renders the resolved records into a config file
// and passes it to codex, then removes the ephemeral directory (ADR 0044 D6).
func TestCodexProviderMaterializesCapabilityRecords(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args.txt")
	bin := testfake.Install(t, dir, "codex-records", testfake.Spec{
		Stdout:       "done\n",
		RecordArgsTo: argsFile,
	})
	workspace := t.TempDir()
	_, err := codex.NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Model:        "gpt-5.5",
		Prompt:       "task",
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
		if line == "--config" && i+1 < len(lines) {
			configPath = lines[i+1]
		}
	}
	if configPath == "" {
		t.Fatalf("the adapter did not pass the materialized config: %v", lines)
	}
	if !strings.HasPrefix(configPath, filepath.Join(workspace, ".pandorx", "materialized", "codex")) {
		t.Errorf("config path %q is not the ephemeral bundle of the workspace", configPath)
	}
	if _, err := os.Stat(filepath.Dir(configPath)); !os.IsNotExist(err) {
		t.Errorf("the ephemeral bundle was not cleaned up: %v", err)
	}
}
