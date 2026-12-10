package antigravity

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

func fakeAgy(t *testing.T, response string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "agy")
	script := `#!/usr/bin/env bash
set -e
if [ -n "$AGY_ARGS_LOG" ]; then printf '%s\n' "$@" > "$AGY_ARGS_LOG"; fi
if [ -n "$AGY_ENV_LOG" ]; then printf '%s' "$AGY_TEST_VALUE" > "$AGY_ENV_LOG"; fi
if [ -n "$AGY_STDIN_LOG" ]; then cat > "$AGY_STDIN_LOG"; fi
` + response + `
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake agy: %v", err)
	}
	return path
}

func TestProviderName(t *testing.T) {
	if got := New().Name(); got != "antigravity" {
		t.Fatalf("Name() = %q", got)
	}
}

func TestCompleteUsesStreamInputAndExtraEnv(t *testing.T) {
	argsLog := filepath.Join(t.TempDir(), "args")
	envLog := filepath.Join(t.TempDir(), "env")
	stdinLog := filepath.Join(t.TempDir(), "stdin")
	bin := fakeAgy(t, `printf 'hello world\n'`)
	p := NewWithBinary(bin)
	p.ExtraEnv = []string{"AGY_ARGS_LOG=" + argsLog, "AGY_ENV_LOG=" + envLog, "AGY_STDIN_LOG=" + stdinLog, "AGY_TEST_VALUE=from-extra-env"}
	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{Model: "gemini", Prompt: "say hi"})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Output != "hello world\n" {
		t.Fatalf("Output = %q", resp.Output)
	}
	args, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(string(args), "\n"), "\n")
	settingsPath := gotArgumentValue(got, "--settings")
	if !containsArgument(got, "--print=") || !hasArgumentPair(got, "--input-format", "stream-json") || !hasArgumentPair(got, "--output-format", "stream-json") || !hasArgumentPair(got, "--model", "gemini") || settingsPath == "" || !strings.HasSuffix(settingsPath, "settings.json") || containsArgument(got, "--print=say hi") || containsArgument(got, "--effort") || containsArgument(got, "--json-schema") || containsArgument(got, "say hi") {
		t.Fatalf("unexpected args: %#v", got)
	}
	stdin, err := os.ReadFile(stdinLog)
	if err != nil {
		t.Fatal(err)
	}
	var message struct {
		Event   string `json:"event"`
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal(stdin, &message); err != nil {
		t.Fatalf("decode stdin message: %v", err)
	}
	if message.Event != "user" || message.Message.Content != "say hi" {
		t.Fatalf("stdin message = %+v, want user prompt say hi", message)
	}
	env, err := os.ReadFile(envLog)
	if err != nil {
		t.Fatal(err)
	}
	if string(env) != "from-extra-env" {
		t.Fatalf("extra env = %q", env)
	}
}

func hasArgumentPair(args []string, name, value string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == name && args[i+1] == value {
			return true
		}
	}
	return false
}

func gotArgumentValue(args []string, name string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == name {
			return args[i+1]
		}
	}
	return ""
}

func containsArgument(args []string, value string) bool {
	for _, arg := range args {
		if arg == value {
			return true
		}
	}
	return false
}

// TestCompleteRunsInTheAssignedWorkspace proves that the agent executes in
// the workspace the delegation assigned, not in the directory of the caller.
// A provider that reads the workspace but starts somewhere else reviews the
// wrong tree.
func TestCompleteRunsInTheAssignedWorkspace(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "cwd")
	bin := fakeAgy(t, `pwd > "$AGY_CWD_LOG"
printf 'ok\n'`)
	p := NewWithBinary(bin)
	p.ExtraEnv = []string{"AGY_CWD_LOG=" + logPath}
	workspace := t.TempDir()
	if _, err := p.Complete(context.Background(), run_flow.ProviderRequest{Model: "m", Prompt: "where", WorkspaceDir: workspace}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	got, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != workspace {
		t.Fatalf("agy ran in %q, want %q", strings.TrimSpace(string(got)), workspace)
	}
}

func TestCompleteParsesJSONResultEnvelope(t *testing.T) {
	bin := fakeAgy(t, `printf '%s\n' '{"conversation_id":"conv-1","status":"SUCCESS","response":"hello from agy","usage":{"input_tokens":0,"output_tokens":4,"thinking_tokens":1,"total_tokens":4}}'`)
	resp, err := NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{Model: "gemini", Prompt: "say hi"})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Output != "hello from agy" || resp.TokensIn != 0 || resp.TokensOut != 4 {
		t.Fatalf("response = %+v", resp)
	}
	if resp.TokensInMeasured == nil || !*resp.TokensInMeasured || resp.TokensOutMeasured == nil || !*resp.TokensOutMeasured {
		t.Fatalf("reported metrics must be measured: %+v", resp)
	}
	if resp.CostMeasured == nil || *resp.CostMeasured {
		t.Fatalf("missing cost must remain unmeasured: %+v", resp)
	}
}

func TestCompleteParsesDocumentedCapturedJSON(t *testing.T) {
	fixture, err := os.ReadFile("testdata/documented_json_capture.json")
	if err != nil {
		t.Fatal(err)
	}
	bin := fakeAgy(t, "cat <<'EOF'\n"+string(fixture)+"EOF")
	resp, err := NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{Model: "gemini", Prompt: "capture"})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Output != "PANDORX_CAPTURE_OK.\n" || resp.TokensIn != 10415 || resp.TokensOut != 657 {
		t.Fatalf("documented captured response = %+v", resp)
	}
}

func TestCompleteParsesLensFindingsFromJSONResponse(t *testing.T) {
	finding := `[{"id":"f_0000000000000001","location":"x.go:2","severity":"minor","claim":"rename","evidence":"name is unclear","evidence_class":"direct","causal_disposition":"introduced"}]`
	bin := fakeAgy(t, `printf '%s\n' '{"status":"SUCCESS","response":`+strconv.Quote(finding)+`}'`)
	resp, err := NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Model: "gemini", Prompt: "review", Lens: orchestration.LensSpecsContract,
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Output != finding || len(resp.Findings) != 1 || resp.Findings[0].ID != "f_0000000000000001" {
		t.Fatalf("response = %+v", resp)
	}
}

// TestThePromptTravelsOnStdin proves that a prompt that looks like a flag
// remains prompt data rather than becoming a CLI argument.
func TestThePromptTravelsOnStdin(t *testing.T) {
	argsLog := filepath.Join(t.TempDir(), "args")
	stdinLog := filepath.Join(t.TempDir(), "stdin")
	bin := fakeAgy(t, `printf 'ok\n'`)
	p := NewWithBinary(bin)
	p.ExtraEnv = []string{"AGY_ARGS_LOG=" + argsLog, "AGY_STDIN_LOG=" + stdinLog}
	if _, err := p.Complete(context.Background(), run_flow.ProviderRequest{Model: "m", Prompt: "--model otro"}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	args, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(string(args), "\n"), "\n")
	if !containsArgument(got, "--print=") || containsArgument(got, "--model otro") || containsArgument(got, "--print=--model otro") {
		t.Fatalf("prompt was passed as an argument: %#v", got)
	}
	stdin, err := os.ReadFile(stdinLog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stdin), `"content":"--model otro"`) {
		t.Fatalf("stdin = %q, want prompt preserved as data", stdin)
	}
}

func TestCompleteSendsLongPromptThroughStdin(t *testing.T) {
	stdinLog := filepath.Join(t.TempDir(), "stdin")
	bin := fakeAgy(t, `printf 'ok\n'`)
	p := NewWithBinary(bin)
	p.ExtraEnv = []string{"AGY_STDIN_LOG=" + stdinLog}
	prompt := strings.Repeat("x", 256*1024)
	if _, err := p.Complete(context.Background(), run_flow.ProviderRequest{Model: "m", Prompt: prompt}); err != nil {
		t.Fatalf("Complete with long prompt: %v", err)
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
	if message.Message.Content != prompt {
		t.Fatalf("stdin prompt length = %d, want %d", len(message.Message.Content), len(prompt))
	}
}

func TestCompleteLensParsing(t *testing.T) {
	cases := []struct {
		name, output string
		want         int
	}{
		{"array", `[{"id":"f_a1b2c3d4e5f60718","location":"x.go:1","severity":"major","claim":"oops"}]`, 1},
		{"fence", "```json\n[{\"id\":\"f_0000000000000001\",\"location\":\"x.go:2\",\"severity\":\"minor\",\"claim\":\"rename\"}]\n```", 1},
		{"invalid skipped", `[{"id":"f_a1b2c3d4e5f60718","location":"x.go:1","severity":"major","claim":"ok"},{"id":"bad","severity":"major","claim":"skip"}]`, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := NewWithBinary(fakeAgy(t, "printf '%s\\n' '"+strings.ReplaceAll(tc.output, "'", "'\\''")+"'"))
			resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{Model: "m", Prompt: "review", Lens: orchestration.LensSpecsContract})
			if err != nil {
				t.Fatal(err)
			}
			if len(resp.Findings) != tc.want {
				t.Fatalf("findings = %d, want %d", len(resp.Findings), tc.want)
			}
			if tc.want > 0 && resp.Findings[0].Lens != orchestration.LensSpecsContract {
				t.Fatalf("lens = %q", resp.Findings[0].Lens)
			}
		})
	}
}

func TestCompleteFailureIncludesStreams(t *testing.T) {
	bin := fakeAgy(t, `printf 'stdout diagnostic\n'; printf 'stderr diagnostic\n' >&2; exit 7`)
	_, err := NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{Model: "m", Prompt: "x"})
	if err == nil || !strings.Contains(err.Error(), "stdout diagnostic") || !strings.Contains(err.Error(), "stderr diagnostic") {
		t.Fatalf("error = %v", err)
	}
}

func TestCompleteTimeout(t *testing.T) {
	bin := fakeAgy(t, `sleep 1`)
	p := NewWithBinary(bin)
	p.Timeout = 10 * time.Millisecond
	_, err := p.Complete(context.Background(), run_flow.ProviderRequest{Model: "m", Prompt: "x"})
	if err == nil || !strings.Contains(err.Error(), "timeout") {
		t.Fatalf("error = %v", err)
	}
}

func TestMissingBinaryAndChangedLines(t *testing.T) {
	if _, err := NewWithBinary("/no/such/agy").Complete(context.Background(), run_flow.ProviderRequest{}); err == nil || !strings.Contains(err.Error(), "pinned binary") {
		t.Fatalf("error = %v", err)
	}
	p := New()
	if got := p.CountChangedLines("a\nb", "a\nb"); got != 0 {
		t.Fatal(got)
	}
	if got := p.CountChangedLines("a\nb", "a\nb\nc\nd"); got != 2 {
		t.Fatal(got)
	}
}

// TestCompleteReportsStderrWhenStdoutIsEmpty proves Issue #189:
// When agy exits with code 0 but stdout is empty and stderr contains diagnostics
// (such as headless auto-denial of permissions), Complete returns an error
// with the stderr message instead of returning a silent empty output.
func TestCompleteReportsStderrWhenStdoutIsEmpty(t *testing.T) {
	bin := fakeAgy(t, `printf 'jetski: no output produced — a tool required the "write_file" permission\n' >&2; exit 0`)
	p := NewWithBinary(bin)
	_, err := p.Complete(context.Background(), run_flow.ProviderRequest{Model: "m", Prompt: "write code"})
	if err == nil {
		t.Fatal("expected error when stdout is empty and stderr is populated")
	}
	if !strings.Contains(err.Error(), "write_file") {
		t.Fatalf("expected error to mention 'write_file', got: %v", err)
	}
}

// TestCompleteCleansUpMaterializedSettings verifies that the ephemeral settings.json
// generated for agy is removed once Complete() finishes.
func TestCompleteCleansUpMaterializedSettings(t *testing.T) {
	argsLog := filepath.Join(t.TempDir(), "args")
	bin := fakeAgy(t, "printf 'done\n'")
	p := NewWithBinary(bin)
	p.ExtraEnv = []string{"AGY_ARGS_LOG=" + argsLog}
	ws := t.TempDir()
	_, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Model:        "m",
		Prompt:       "test",
		WorkspaceDir: ws,
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}

	args, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(args), "\n"), "\n")
	var settingsPath string
	for i, l := range lines {
		if l == "--settings" && i+1 < len(lines) {
			settingsPath = lines[i+1]
			break
		}
	}
	if settingsPath == "" {
		t.Fatal("expected --settings flag in args")
	}

	if _, err := os.Stat(settingsPath); !os.IsNotExist(err) {
		t.Errorf("expected settings file %s to be deleted after Complete(), err: %v", settingsPath, err)
	}
}
