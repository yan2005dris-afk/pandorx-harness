package claude

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// uuidV4Pattern matches the canonical textual form of a version 4 UUID.
var uuidV4Pattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// recordingClaudeScript writes a fake `claude` that records its argv, one
// argument per line, and its stdin, so the test can assert on the flags the
// adapter built and on the prompt it sent.
func recordingClaudeScript(t *testing.T, response string) (binary string, argsLog, stdinLog string) {
	t.Helper()
	dir := t.TempDir()
	argsLog = filepath.Join(dir, "args")
	stdinLog = filepath.Join(dir, "stdin")
	path := filepath.Join(dir, "claude")
	script := `#!/usr/bin/env bash
set -e
if [ -n "$FAKE_CLAUDE_ARGS_LOG" ]; then printf '%s\n' "$@" > "$FAKE_CLAUDE_ARGS_LOG"; fi
if [ -n "$FAKE_CLAUDE_STDIN_LOG" ]; then cat > "$FAKE_CLAUDE_STDIN_LOG"; fi
cat <<'EOF'
` + response + `
EOF
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write mock script: %v", err)
	}
	return path, argsLog, stdinLog
}

// recordedStdin reads back the stdin the fake `claude` received.
func recordedStdin(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read stdin log: %v", err)
	}
	return string(data)
}

// recordedArgs reads back the argv the fake `claude` received.
func recordedArgs(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read args log: %v", err)
	}
	trimmed := strings.TrimSuffix(string(data), "\n")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

// argIndex returns the position of a flag, or -1 when the flag is absent.
func argIndex(args []string, flag string) int {
	for i, a := range args {
		if a == flag {
			return i
		}
	}
	return -1
}

// TestCompleteFirstTurnOpensSession covers the opening of a conversation:
// with no session id in the request the adapter opens one and answers with
// the id it opened.
func TestCompleteFirstTurnOpensSession(t *testing.T) {
	bin, argsLog, stdinLog := recordingClaudeScript(t, "hello world")
	p := NewWithBinary(bin)
	p.ExtraEnv = []string{"FAKE_CLAUDE_ARGS_LOG=" + argsLog, "FAKE_CLAUDE_STDIN_LOG=" + stdinLog}

	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Provider: "claude", Model: "opus-4", Prompt: "say hi",
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.SessionResumed {
		t.Fatal("SessionResumed = true on the first turn")
	}
	if !uuidV4Pattern.MatchString(resp.SessionID) {
		t.Fatalf("SessionID = %q, want a v4 uuid", resp.SessionID)
	}

	args := recordedArgs(t, argsLog)
	idx := argIndex(args, "--session-id")
	if idx < 0 {
		t.Fatalf("args = %#v, want --session-id", args)
	}
	if idx+1 >= len(args) || args[idx+1] != resp.SessionID {
		t.Fatalf("--session-id value = %#v, want %q", args[idx+1:], resp.SessionID)
	}
	if argIndex(args, "--resume") >= 0 {
		t.Fatalf("args = %#v, want no --resume on the first turn", args)
	}
	if containsArg(args, "say hi") {
		t.Fatalf("args = %#v, want the prompt on stdin, not in argv", args)
	}
	if got := recordedStdin(t, stdinLog); got != "say hi" {
		t.Fatalf("stdin = %q, want the prompt", got)
	}
}

// TestCompleteLaterTurnResumesSession covers the continuation: the adapter
// resumes the session it was given and does not open a second one.
func TestCompleteLaterTurnResumesSession(t *testing.T) {
	bin, argsLog, stdinLog := recordingClaudeScript(t, "hello again")
	p := NewWithBinary(bin)
	p.ExtraEnv = []string{"FAKE_CLAUDE_ARGS_LOG=" + argsLog, "FAKE_CLAUDE_STDIN_LOG=" + stdinLog}

	const sessionID = "11111111-2222-4333-8444-555555555555"
	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Provider: "claude", Model: "opus-4", Prompt: "say hi again",
		SessionID: sessionID,
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.SessionID != sessionID {
		t.Fatalf("SessionID = %q, want %q", resp.SessionID, sessionID)
	}
	if !resp.SessionResumed {
		t.Fatal("SessionResumed = false on a resumed turn")
	}

	args := recordedArgs(t, argsLog)
	idx := argIndex(args, "--resume")
	if idx < 0 {
		t.Fatalf("args = %#v, want --resume", args)
	}
	if idx+1 >= len(args) || args[idx+1] != sessionID {
		t.Fatalf("--resume value = %#v, want %q", args[idx+1:], sessionID)
	}
	if argIndex(args, "--session-id") >= 0 {
		t.Fatalf("args = %#v, want no --session-id on a resumed turn", args)
	}
	if containsArg(args, "say hi again") {
		t.Fatalf("args = %#v, want the prompt on stdin, not in argv", args)
	}
	if got := recordedStdin(t, stdinLog); got != "say hi again" {
		t.Fatalf("stdin = %q, want the prompt", got)
	}
}

// TestCompleteRunsInTheWorkspace covers the working directory: the CLI must
// see the workspace it was given, not the directory Pandorx happens to run in.
func TestCompleteRunsInTheWorkspace(t *testing.T) {
	workspace := t.TempDir()
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	script := `#!/usr/bin/env bash
set -e
pwd
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write mock script: %v", err)
	}

	resp, err := NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Provider: "claude", Model: "opus-4", Prompt: "x", WorkspaceDir: workspace,
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if got := strings.TrimSpace(resp.Output); got != workspace {
		t.Fatalf("the CLI ran in %q, want the workspace %q", got, workspace)
	}
}

// TestCompleteFailedResumeOpensNoSession guards the degradation path: a
// resume that fails because the provider forgot the session is reported once,
// typed as expired, with no session id, and the adapter never retries in a
// loop.
func TestCompleteFailedResumeOpensNoSession(t *testing.T) {
	dir := t.TempDir()
	callsLog := filepath.Join(dir, "calls")
	bin := filepath.Join(dir, "claude")
	script := `#!/usr/bin/env bash
set -e
echo "call" >> "$FAKE_CLAUDE_CALLS_LOG"
printf 'No conversation found with session ID\n' >&2
exit 1
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write mock script: %v", err)
	}

	p := NewWithBinary(bin)
	p.ExtraEnv = []string{"FAKE_CLAUDE_CALLS_LOG=" + callsLog}

	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Provider: "claude", Model: "opus-4", Prompt: "say hi again",
		SessionID: "11111111-2222-4333-8444-555555555555",
	})
	if err == nil {
		t.Fatal("expected an error when the resume fails")
	}
	if !errors.Is(err, orchestration.ErrSessionExpired) {
		t.Fatalf("error = %v, want it typed as %v", err, orchestration.ErrSessionExpired)
	}
	if resp.SessionID != "" {
		t.Fatalf("SessionID = %q, want empty so the harness opens a new session", resp.SessionID)
	}
	if resp.SessionResumed {
		t.Fatal("SessionResumed = true after a failed resume")
	}

	calls, err := os.ReadFile(callsLog)
	if err != nil {
		t.Fatalf("read calls log: %v", err)
	}
	if got := strings.Count(string(calls), "call"); got != 1 {
		t.Fatalf("the CLI ran %d times, want exactly 1", got)
	}
}

// TestCompleteKeepsOneSessionPerConversation covers the criterion of S1 at
// the adapter level: two consecutive turns of the same conversation travel
// with the same session id, and the first one opens it.
func TestCompleteKeepsOneSessionPerConversation(t *testing.T) {
	bin, argsLog, _ := recordingClaudeScript(t, "hello world")
	p := NewWithBinary(bin)
	p.ExtraEnv = []string{"FAKE_CLAUDE_ARGS_LOG=" + argsLog}

	first, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Provider: "claude", Model: "opus-4", Prompt: "review my documentation",
	})
	if err != nil {
		t.Fatalf("Complete (first turn): %v", err)
	}
	second, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Provider: "claude", Model: "opus-4", Prompt: "what did we decide?",
		SessionID: first.SessionID,
	})
	if err != nil {
		t.Fatalf("Complete (second turn): %v", err)
	}
	if first.SessionID == "" {
		t.Fatal("the first turn opened no session")
	}
	if second.SessionID != first.SessionID {
		t.Fatalf("SessionID = %q on the second turn, want %q", second.SessionID, first.SessionID)
	}
	if !second.SessionResumed {
		t.Fatal("SessionResumed = false on the second turn")
	}
	if first.SessionResumed {
		t.Fatal("SessionResumed = true on the first turn")
	}
}

// TestCompleteMaterializesCapabilitiesInSessionMode covers S4 on the Claude
// side: the skills and the MCP servers are materialized in session mode too,
// so the orchestrator can read the workspace it was given.
func TestCompleteMaterializesCapabilitiesInSessionMode(t *testing.T) {
	workspace := t.TempDir()
	bin, argsLog, _ := recordingClaudeScript(t, "hello world")
	p := NewWithBinary(bin)
	p.ExtraEnv = []string{"FAKE_CLAUDE_ARGS_LOG=" + argsLog}

	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Provider: "claude", Model: "opus-4", Prompt: "say hi",
		WorkspaceDir: workspace,
		CapabilityRecords: &run_flow.CapabilityRecords{
			Skills: []governance.Skill{{ID: "review", Description: "Review carefully", Source: "catalog"}},
		},
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.SessionID == "" {
		t.Fatal("SessionID is empty")
	}

	args := recordedArgs(t, argsLog)
	if argIndex(args, "--add-dir") < 0 {
		t.Fatalf("args = %#v, want --add-dir in session mode", args)
	}
	if argIndex(args, "--session-id") < 0 {
		t.Fatalf("args = %#v, want --session-id in session mode", args)
	}
	skillDir := filepath.Join(workspace, ".pandorx", "materialized", "claude", "skills", "review")
	if !containsArg(args, skillDir) {
		t.Fatalf("args = %#v, want the materialized skill dir %q", args, skillDir)
	}
}

// containsArg reports whether the argument list holds a value.
func containsArg(args []string, value string) bool {
	for _, a := range args {
		if a == value {
			return true
		}
	}
	return false
}
