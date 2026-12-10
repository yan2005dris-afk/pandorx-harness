package claude

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// mockClaudeScript writes a tiny shell script that pretends to be `claude`.
// The script reads JSON from the FAKE_CLAUDE_LOG file (if set) and emits
// it on stdout; otherwise it emits a deterministic canned response. The
// received prompt is echoed to FAKE_CLAUDE_PROMPT_LOG so tests can assert
// on what was passed.
func mockClaudeScript(t *testing.T, response string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "claude")
	script := `#!/usr/bin/env bash
set -e
if [ -n "$FAKE_CLAUDE_PROMPT_LOG" ]; then
  while [ $# -gt 0 ]; do
    case "$1" in
      --prompt)
        echo "$2" > "$FAKE_CLAUDE_PROMPT_LOG"
        shift 2
        ;;
      *)
        shift
        ;;
    esac
  done
fi
cat <<'EOF'
` + response + `
EOF
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write mock script: %v", err)
	}
	return path
}

func TestProviderName(t *testing.T) {
	if New().Name() != "claude" {
		t.Fatalf("Name() = %q", New().Name())
	}
}

func TestCompleteReturnsResponse(t *testing.T) {
	bin := mockClaudeScript(t, "hello world")
	p := NewWithBinary(bin)
	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Provider: "claude", Model: "opus-4", Prompt: "say hi",
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Output != "hello world\n" {
		t.Fatalf("Output = %q", resp.Output)
	}
	if len(resp.Findings) != 0 {
		t.Fatalf("expected no findings for non-lens call, got %d", len(resp.Findings))
	}
}

func TestCompleteUnwrapsJSONAndTracksMeasuredZero(t *testing.T) {
	bin := mockClaudeScript(t, `{"type":"result","subtype":"success","result":"hello from JSON","usage":{"input_tokens":0,"output_tokens":7},"total_cost_usd":0}`)
	resp, err := NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{Model: "opus-4", Prompt: "say hi"})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Output != "hello from JSON" || resp.TokensIn != 0 || resp.TokensOut != 7 || resp.CostUSD != 0 {
		t.Fatalf("response = %+v", resp)
	}
	if resp.TokensInMeasured == nil || !*resp.TokensInMeasured || resp.TokensOutMeasured == nil || !*resp.TokensOutMeasured || resp.CostMeasured == nil || !*resp.CostMeasured {
		t.Fatalf("reported metrics must be marked measured, including zero: %+v", resp)
	}
}

func TestCompleteParsesCapturedJSONUsage(t *testing.T) {
	fixture, err := os.ReadFile("testdata/captured_result.json")
	if err != nil {
		t.Fatal(err)
	}
	resp, err := NewWithBinary(mockClaudeScript(t, string(fixture))).Complete(context.Background(), run_flow.ProviderRequest{Model: "sonnet", Prompt: "capture"})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Output != "PANDORX_CAPTURE_OK." || resp.TokensIn != 60216 || resp.TokensOut != 18 || resp.CostUSD != 0.2036585 {
		t.Fatalf("captured response = %+v", resp)
	}
	if resp.TokensInMeasured == nil || !*resp.TokensInMeasured || resp.TokensOutMeasured == nil || !*resp.TokensOutMeasured || resp.CostMeasured == nil || !*resp.CostMeasured {
		t.Fatalf("captured metrics must be marked measured: %+v", resp)
	}
}

func TestCompleteParsesLensFindingsFromJSONResult(t *testing.T) {
	finding := `[{"id":"f_a1b2c3d4e5f60718","location":"x.go:1","severity":"major","claim":"bug","evidence":"reproduced","evidence_class":"direct","causal_disposition":"introduced"}]`
	bin := mockClaudeScript(t, `{"type":"result","result":`+strconv.Quote(finding)+`}`)
	resp, err := NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Model: "opus-4", Prompt: "review", Lens: orchestration.LensSpecsContract,
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Output != finding || len(resp.Findings) != 1 || resp.Findings[0].ID != "f_a1b2c3d4e5f60718" {
		t.Fatalf("response = %+v", resp)
	}
}

func TestCompleteLensParsesJSONArray(t *testing.T) {
	findingsJSON := `[{"id":"f_a1b2c3d4e5f60718","location":"x.go:1","severity":"major","claim":"oops","evidence":"seen at runtime","evidence_class":"direct","causal_disposition":"introduced"}]`
	bin := mockClaudeScript(t, findingsJSON)
	p := NewWithBinary(bin)
	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Provider: "claude", Model: "haiku-4", Prompt: "review",
		Lens: orchestration.LensSpecsContract,
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if len(resp.Findings) != 1 {
		t.Fatalf("expected 1 finding, got %d", len(resp.Findings))
	}
	if resp.Findings[0].Lens != orchestration.LensSpecsContract {
		t.Fatalf("lens = %q want specs-contract", resp.Findings[0].Lens)
	}
	if resp.Findings[0].Severity != orchestration.SeverityMajor {
		t.Fatalf("severity = %q want major", resp.Findings[0].Severity)
	}
}

func TestCompleteLensParsesJSONInFence(t *testing.T) {
	findingsJSON := "```json\n" + `[{"id":"f_0000000000000001","location":"y.go:2","severity":"minor","claim":"rename"}]` + "\n```\n"
	bin := mockClaudeScript(t, findingsJSON)
	p := NewWithBinary(bin)
	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Provider: "claude", Model: "haiku-4", Prompt: "review",
		Lens: orchestration.LensComplexityClarity,
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if len(resp.Findings) != 1 {
		t.Fatalf("expected 1 finding, got %d", len(resp.Findings))
	}
	if resp.Findings[0].Claim != "rename" {
		t.Fatalf("claim = %q", resp.Findings[0].Claim)
	}
}

func TestCompleteLensMalformedReturnsNoFindings(t *testing.T) {
	bin := mockClaudeScript(t, "the model wrote prose, not JSON")
	p := NewWithBinary(bin)
	resp, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Provider: "claude", Model: "haiku-4", Prompt: "review",
		Lens: orchestration.LensSecurityResilience,
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if len(resp.Findings) != 0 {
		t.Fatalf("expected 0 findings, got %d", len(resp.Findings))
	}
	if resp.Output == "" {
		t.Fatal("output must still be surfaced when JSON parse fails")
	}
}

func TestCompleteMissingBinary(t *testing.T) {
	p := NewWithBinary("/nonexistent/path/to/claude")
	_, err := p.Complete(context.Background(), run_flow.ProviderRequest{
		Provider: "claude", Model: "opus-4", Prompt: "x",
	})
	if err == nil {
		t.Fatal("expected error for missing binary")
	}
	if !strings.Contains(err.Error(), "pinned binary") {
		t.Fatalf("expected pinned-binary error, got %v", err)
	}
}

func TestCountChangedLines(t *testing.T) {
	p := New()
	if got := p.CountChangedLines("a\nb\nc", "a\nb\nc"); got != 0 {
		t.Fatalf("equal inputs: got %d", got)
	}
	added := p.CountChangedLines("a\nb", "a\nb\nc\nd")
	if added != 2 {
		t.Fatalf("expected 2 added lines, got %d", added)
	}
}
