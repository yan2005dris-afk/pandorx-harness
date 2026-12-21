package claude

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/provider"
)

// collectDeltas records every fragment the stream hands to the consumer.
func collectDeltas() (func(string) error, func() []string) {
	var deltas []string
	onDelta := func(delta string) error {
		deltas = append(deltas, delta)
		return nil
	}
	return onDelta, func() []string { return deltas }
}

// TestCompleteStreamForwardsTextDeltasAndProjectsTheResult pins the streaming
// projection: only text deltas reach the consumer, and the final response
// carries the same text, usage, cost and session Complete would give.
func TestCompleteStreamForwardsTextDeltasAndProjectsTheResult(t *testing.T) {
	output := strings.Join([]string{
		`{"type":"system","subtype":"init","session_id":"cli-session"}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"not shown"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Hola "}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"mundo"}}}`,
		`{"type":"result","subtype":"success","result":"Hola mundo","usage":{"input_tokens":10,"cache_read_input_tokens":2,"output_tokens":3},"total_cost_usd":0.25}`,
	}, "\n") + "\n"
	bin, argsLog, _ := recordingClaudeScript(t, output)
	p := NewWithBinary(bin)
	p.ExtraEnv = []string{"FAKE_CLAUDE_ARGS_LOG=" + argsLog}

	onDelta, deltas := collectDeltas()
	resp, err := p.CompleteStream(context.Background(), provider.ProviderRequest{Model: "opus-4", Prompt: "hola"}, onDelta)
	if err != nil {
		t.Fatalf("CompleteStream: %v", err)
	}
	if got := strings.Join(deltas(), ""); got != "Hola mundo" {
		t.Fatalf("deltas = %q, want the answer fragments", got)
	}
	if resp.Output != "Hola mundo" || resp.TokensIn != 12 || resp.TokensOut != 3 || resp.CostUSD != 0.25 {
		t.Fatalf("response = %+v, want the same projection as Complete", resp)
	}
	if resp.SessionID == "" || resp.SessionResumed {
		t.Fatalf("session = (%q, resumed=%v), want a fresh session", resp.SessionID, resp.SessionResumed)
	}
	args := recordedArgs(t, argsLog)
	for _, flag := range []string{"--verbose", "--include-partial-messages"} {
		if argIndex(args, flag) < 0 {
			t.Fatalf("args = %#v, want %s", args, flag)
		}
	}
}

// TestCompleteStreamFallsBackWhenTheCLIRejectsStreaming covers an installed CLI
// without stream-json: the turn is answered by the batch invocation.
func TestCompleteStreamFallsBackWhenTheCLIRejectsStreaming(t *testing.T) {
	dir := t.TempDir()
	argsLog := filepath.Join(dir, "args")
	bin := filepath.Join(dir, "claude")
	script := `#!/usr/bin/env bash
printf '%s\n' "$*" >> "$FAKE_CLAUDE_ARGS_LOG"
case "$*" in
  *stream-json*)
    echo "error: unknown option '--include-partial-messages'" >&2
    exit 1
    ;;
esac
printf '%s\n' '{"type":"result","result":"batch answer","usage":{"output_tokens":2}}'
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write mock script: %v", err)
	}
	p := NewWithBinary(bin)
	p.ExtraEnv = []string{"FAKE_CLAUDE_ARGS_LOG=" + argsLog}

	onDelta, deltas := collectDeltas()
	resp, err := p.CompleteStream(context.Background(), provider.ProviderRequest{Model: "opus-4", Prompt: "x"}, onDelta)
	if err != nil {
		t.Fatalf("CompleteStream: %v", err)
	}
	if resp.Output != "batch answer" || len(deltas()) != 0 {
		t.Fatalf("response = %q deltas = %#v, want the batch answer without deltas", resp.Output, deltas())
	}
	data, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatalf("read args log: %v", err)
	}
	calls := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(calls) != 2 || !strings.Contains(calls[0], "stream-json") || strings.Contains(calls[1], "stream-json") {
		t.Fatalf("calls = %#v, want one streaming attempt and one batch run", calls)
	}
}

// TestStreamParserReassemblesLines covers the byte stream: the CLI writes
// chunks, not lines, and may not terminate the last one.
func TestStreamParserReassemblesLines(t *testing.T) {
	var deltas []string
	parser := newStreamParser(func(delta string) error {
		deltas = append(deltas, delta)
		return nil
	}, nil)
	delta := `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"part"}}}`
	result := `{"type":"result","subtype":"success","result":"last","usage":{"output_tokens":1}}`
	half := len(delta) / 2
	_, _ = parser.Write([]byte(delta[:half]))
	if len(deltas) != 0 {
		t.Fatalf("deltas = %#v, want none before the line is complete", deltas)
	}
	_, _ = parser.Write([]byte(delta[half:] + "\n" + result))
	parser.Finish()
	if len(deltas) != 1 || deltas[0] != "part" {
		t.Fatalf("deltas = %#v, want the reassembled fragment", deltas)
	}
	if metrics, ok := parser.Result(); !ok || metrics.Result == nil || *metrics.Result != "last" {
		t.Fatalf("result = %+v (ok=%v), want the unterminated last line", metrics, ok)
	}
}

// TestStreamParserStopsAfterAConsumerError proves the parser cancels the run
// and forwards nothing else once the consumer rejects a delta.
func TestStreamParserStopsAfterAConsumerError(t *testing.T) {
	canceled, calls := false, 0
	parser := newStreamParser(func(string) error {
		calls++
		return errors.New("stop")
	}, func() { canceled = true })
	delta := `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"x"}}}` + "\n"
	_, _ = parser.Write([]byte(delta + delta))
	if calls != 1 || !canceled || parser.DeltaError() == nil {
		t.Fatalf("calls=%d canceled=%v err=%v, want one call and a cancelled run", calls, canceled, parser.DeltaError())
	}
}
