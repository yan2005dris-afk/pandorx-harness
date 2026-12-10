package antigravity

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

type signalWriter struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	first chan struct{}
	once  sync.Once
}

func (w *signalWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n, err := w.buf.Write(p)
	if n > 0 {
		w.once.Do(func() { close(w.first) })
	}
	return n, err
}

func (w *signalWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func TestCompleteStreamsResponseBeforeProcessExit(t *testing.T) {
	argsLog := filepath.Join(t.TempDir(), "args")
	bin := fakeAgy(t, `printf '%s\n' '{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"partial response"}}'
sleep 0.3
printf '%s\n' '{"event":"result","result":{"conversation_id":"conv-stream","status":"SUCCESS","response":"partial response","usage":{"input_tokens":1,"output_tokens":2}}}'`)
	p := NewWithBinary(bin)
	p.Timeout = 5 * time.Second
	p.ExtraEnv = []string{"AGY_ARGS_LOG=" + argsLog}
	writer := &signalWriter{first: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		_, err := p.Complete(context.Background(), run_flow.ProviderRequest{
			Model: "gemini", Prompt: "stream", LiveWriter: writer,
		})
		done <- err
	}()

	select {
	case <-writer.first:
	case <-time.After(time.Second):
		t.Fatal("no live output arrived before the child exited")
	}
	select {
	case err := <-done:
		t.Fatalf("Complete returned before delayed result event: %v", err)
	default:
	}
	if got := writer.String(); !strings.Contains(got, "partial response") {
		t.Fatalf("live output = %q, want streamed response text", got)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Complete: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Complete did not finish after the result event")
	}

	args, err := os.ReadFile(argsLog)
	if err != nil {
		t.Fatal(err)
	}
	gotArgs := strings.Split(strings.TrimSpace(string(args)), "\n")
	if !hasArgumentPair(gotArgs, "--output-format", "stream-json") {
		t.Fatalf("args = %#v, want stream-json output", gotArgs)
	}
}

func TestLiveWriterForwardsOnlyAgentResponseText(t *testing.T) {
	var got strings.Builder
	live := newLiveWriter(&got)
	_, _ = live.Write([]byte(`{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"visible"}}` + "\n"))
	_, _ = live.Write([]byte(`{"event":"step_update","step_update":{"step_type":"tool","text_delta":"hidden"}}` + "\n"))
	_, _ = live.Write([]byte(`{"event":"result","result":{"status":"SUCCESS"}}` + "\n"))
	if got.String() != "visible\n" {
		t.Fatalf("live output = %q, want only response delta and result separator", got.String())
	}
}

// Deltas captured from agy 1.5.23 split words across events; the live view
// must concatenate them verbatim instead of breaking a line after each one.
func TestLiveWriterConcatenatesSplitDeltas(t *testing.T) {
	var got strings.Builder
	live := newLiveWriter(&got)
	for _, delta := range []string{"one two thre", "e four five", " six\n", "seven"} {
		line := `{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":` + strconv.Quote(delta) + `}}` + "\n"
		_, _ = live.Write([]byte(line))
	}
	_, _ = live.Write([]byte(`{"event":"result","result":{"status":"SUCCESS"}}` + "\n"))
	if want := "one two three four five six\nseven\n"; got.String() != want {
		t.Fatalf("live output = %q, want %q", got.String(), want)
	}
}

func TestLiveWriterResultDoesNotDoubleNewline(t *testing.T) {
	var got strings.Builder
	live := newLiveWriter(&got)
	_, _ = live.Write([]byte(`{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"done\n"}}` + "\n"))
	_, _ = live.Write([]byte(`{"event":"result","result":{"status":"SUCCESS"}}` + "\n"))
	if got.String() != "done\n" {
		t.Fatalf("live output = %q, want a single trailing newline", got.String())
	}
}

func TestCompleteParsesStreamResultMetricsAndSession(t *testing.T) {
	bin := fakeAgy(t, `printf '%s\n' '{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"answer"}}'
printf '%s\n' '{"event":"result","result":{"conversation_id":"conv-stream","status":"SUCCESS","response":"answer","usage":{"input_tokens":0,"output_tokens":4,"thinking_tokens":90,"total_tokens":94}}}'`)
	resp, err := NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Model: "gemini", Prompt: "usage",
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Output != "answer" || resp.SessionID != "conv-stream" || resp.SessionResumed {
		t.Fatalf("response/session = (%q, %q, resumed=%v)", resp.Output, resp.SessionID, resp.SessionResumed)
	}
	if resp.TokensIn != 0 || resp.TokensOut != 4 {
		t.Fatalf("tokens = (%d in, %d out), want reported input_tokens/output_tokens only", resp.TokensIn, resp.TokensOut)
	}
	if resp.TokensInMeasured == nil || !*resp.TokensInMeasured || resp.TokensOutMeasured == nil || !*resp.TokensOutMeasured {
		t.Fatalf("reported token counts must be measured: %+v", resp)
	}
	if resp.CostMeasured == nil || *resp.CostMeasured {
		t.Fatalf("unreported cost must remain unmeasured: %+v", resp)
	}
}

func TestCompleteLeavesMissingStreamMetricsUnmeasured(t *testing.T) {
	bin := fakeAgy(t, `printf '%s\n' '{"event":"result","result":{"conversation_id":"conv","status":"SUCCESS","response":"answer","usage":{"total_tokens":12}}}'`)
	resp, err := NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Model: "gemini", Prompt: "usage",
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.TokensIn != 0 || resp.TokensOut != 0 || resp.TokensInMeasured == nil || *resp.TokensInMeasured || resp.TokensOutMeasured == nil || *resp.TokensOutMeasured {
		t.Fatalf("absent input_tokens/output_tokens must remain unmeasured: %+v", resp)
	}
}

func TestCompleteRejectsStreamWithoutResultEvent(t *testing.T) {
	bin := fakeAgy(t, `printf '%s\n' '{"event":"init","conversation_id":"conv"}'`)
	_, err := NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Model: "gemini", Prompt: "incomplete",
	})
	if err == nil || !strings.Contains(err.Error(), "without a result event") {
		t.Fatalf("Complete error = %v, want missing result event", err)
	}
}

func TestCompleteRejectsSuccessfulResultWithoutResponse(t *testing.T) {
	bin := fakeAgy(t, `printf '%s\n' '{"event":"result","result":{"status":"SUCCESS","conversation_id":"conv"}}'`)
	_, err := NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Model: "gemini", Prompt: "missing response",
	})
	if err == nil || !strings.Contains(err.Error(), "successful result omitted response") {
		t.Fatalf("Complete error = %v, want missing response", err)
	}
}

func TestCompleteRejectsSuccessfulResultWithEmptyResponse(t *testing.T) {
	bin := fakeAgy(t, `printf '%s\n' '{"event":"result","result":{"status":"SUCCESS","conversation_id":"conv","response":""}}'`)
	_, err := NewWithBinary(bin).Complete(context.Background(), run_flow.ProviderRequest{
		Model: "gemini", Prompt: "empty response",
	})
	if err == nil || !strings.Contains(err.Error(), "successful result returned an empty response") {
		t.Fatalf("Complete error = %v, want empty response error", err)
	}
}

func TestCompleteWithRealAgyInTemporaryWorkspace(t *testing.T) {
	if os.Getenv("PANDORX_ANTIGRAVITY_INTEGRATION") != "1" {
		t.Skip("set PANDORX_ANTIGRAVITY_INTEGRATION=1 to run against the installed agy CLI")
	}
	workspace := t.TempDir()
	resp, err := New().Complete(context.Background(), run_flow.ProviderRequest{
		Model:        "gemini-4-hydrogen-low",
		Prompt:       "Reply exactly AGY_PARITY_OK. Do not use tools or modify files.",
		WorkspaceDir: workspace,
		Vars:         map[string]string{"role": "reviewer"},
	})
	if err != nil {
		t.Fatalf("real agy Complete: %v", err)
	}
	if strings.TrimSpace(resp.Output) != "AGY_PARITY_OK" {
		t.Fatalf("real agy output = %q, want AGY_PARITY_OK", resp.Output)
	}
	if resp.SessionID == "" {
		t.Fatal("real agy result omitted conversation_id")
	}
	if resp.TokensInMeasured == nil || !*resp.TokensInMeasured || resp.TokensOutMeasured == nil || !*resp.TokensOutMeasured {
		t.Fatalf("real agy result omitted input/output token metrics: %+v", resp)
	}
}
