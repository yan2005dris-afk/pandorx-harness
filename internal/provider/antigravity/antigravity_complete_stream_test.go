package antigravity

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// TestCompleteStreamForwardsDeltasAndProjectsTheResult pins the streaming
// projection: only agent_response text reaches the consumer, in order, and the
// final response carries the same text, session, usage and provenance
// Complete would give.
func TestCompleteStreamForwardsDeltasAndProjectsTheResult(t *testing.T) {
	bin := fakeAgy(t, `printf '%s\n' '{"event":"init","conversation_id":"conv-stream"}'
printf '%s\n' '{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"Hola "}}'
printf '%s\n' '{"event":"step_update","step_update":{"step_type":"tool","text_delta":"not shown"}}'
printf '%s\n' '{"event":"step_update","step_update":{"step_type":"thinking","text_delta":"not shown either"}}'
printf '%s\n' '{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"mundo"}}'
printf '%s\n' '{"event":"result","result":{"conversation_id":"conv-stream","status":"SUCCESS","response":"Hola mundo","usage":{"input_tokens":10,"output_tokens":3}}}'`)

	onDelta, deltas := collectDeltas()
	resp, err := NewWithBinary(bin).CompleteStream(context.Background(), provider.ProviderRequest{
		Model: "gemini", Prompt: "hola",
	}, onDelta)
	if err != nil {
		t.Fatalf("CompleteStream: %v", err)
	}
	if got := strings.Join(deltas(), ""); got != "Hola mundo" {
		t.Fatalf("deltas = %q, want only the answer fragments in order", got)
	}
	if resp.Output != "Hola mundo" || resp.SessionID != "conv-stream" || resp.SessionResumed {
		t.Fatalf("response/session = (%q, %q, resumed=%v)", resp.Output, resp.SessionID, resp.SessionResumed)
	}
	if resp.TokensIn != 10 || resp.TokensOut != 3 {
		t.Fatalf("tokens = (%d in, %d out), want the result usage", resp.TokensIn, resp.TokensOut)
	}
	if resp.TokensInMeasured == nil || !*resp.TokensInMeasured || resp.TokensOutMeasured == nil || !*resp.TokensOutMeasured {
		t.Fatalf("reported token counts must be measured: %+v", resp)
	}
	if resp.CostMeasured == nil || *resp.CostMeasured {
		t.Fatalf("unreported cost must remain unmeasured: %+v", resp)
	}
}

// TestCompleteStreamDegradesWithoutTheProtocol covers an older CLI that
// answers plain text: no deltas arrive, the turn still answers exactly like
// Complete, and the CLI runs once (the fallback never repeats side effects).
func TestCompleteStreamDegradesWithoutTheProtocol(t *testing.T) {
	runsLog := filepath.Join(t.TempDir(), "runs")
	bin := fakeAgy(t, `printf 'x\n' >> "$AGY_RUNS_LOG"
printf 'plain answer\n'`)
	p := NewWithBinary(bin)
	p.ExtraEnv = []string{"AGY_RUNS_LOG=" + runsLog}

	onDelta, deltas := collectDeltas()
	resp, err := p.CompleteStream(context.Background(), provider.ProviderRequest{Model: "gemini", Prompt: "x"}, onDelta)
	if err != nil {
		t.Fatalf("CompleteStream: %v", err)
	}
	if got := deltas(); len(got) != 0 {
		t.Fatalf("deltas = %#v, want none without the event protocol", got)
	}
	want, err := p.Complete(context.Background(), provider.ProviderRequest{Model: "gemini", Prompt: "x"})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Output != want.Output || resp.Output != "plain answer\n" {
		t.Fatalf("streamed output = %q, Complete = %q", resp.Output, want.Output)
	}
	runs, err := os.ReadFile(runsLog)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(runs), "x"); got != 2 {
		t.Fatalf("CLI runs = %d, want one per call (stream never re-runs the turn)", got)
	}
}

// TestCompleteStreamNilConsumerRunsComplete proves the nil consumer is the
// batch path.
func TestCompleteStreamNilConsumerRunsComplete(t *testing.T) {
	bin := fakeAgy(t, `printf '%s\n' '{"status":"SUCCESS","response":"batch"}'`)
	resp, err := NewWithBinary(bin).CompleteStream(context.Background(), provider.ProviderRequest{Model: "gemini", Prompt: "x"}, nil)
	if err != nil {
		t.Fatalf("CompleteStream: %v", err)
	}
	if resp.Output != "batch" {
		t.Fatalf("output = %q, want the Complete answer", resp.Output)
	}
}

// TestCompleteStreamStopsWhenTheConsumerRejectsADelta proves a rejected
// fragment cancels the run and surfaces as the consumer's error, not as a
// killed process.
func TestCompleteStreamStopsWhenTheConsumerRejectsADelta(t *testing.T) {
	bin := fakeAgy(t, `printf '%s\n' '{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"first"}}'
sleep 5
printf '%s\n' '{"event":"result","result":{"status":"SUCCESS","response":"late"}}'`)
	rejected := errors.New("consumer stopped")
	calls := 0
	start := time.Now()
	_, err := NewWithBinary(bin).CompleteStream(context.Background(), provider.ProviderRequest{
		Model: "gemini", Prompt: "x",
	}, func(string) error {
		calls++
		return rejected
	})
	if !errors.Is(err, rejected) {
		t.Fatalf("error = %v, want the consumer's error", err)
	}
	if calls != 1 {
		t.Fatalf("consumer calls = %d, want the single rejected delta", calls)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("run took %s after the rejection, want the process cancelled", elapsed)
	}
}

// TestCompleteStreamDeliversDeltasBeforeProcessExit proves the fragments
// arrive while agy is still running, not batched when it finishes.
func TestCompleteStreamDeliversDeltasBeforeProcessExit(t *testing.T) {
	bin := fakeAgy(t, `printf '%s\n' '{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"live"}}'
sleep 0.3
printf '%s\n' '{"event":"result","result":{"status":"SUCCESS","response":"live"}}'`)
	first := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := NewWithBinary(bin).CompleteStream(context.Background(), provider.ProviderRequest{
			Model: "gemini", Prompt: "x",
		}, func(string) error {
			select {
			case <-first:
			default:
				close(first)
			}
			return nil
		})
		done <- err
	}()

	select {
	case <-first:
	case <-time.After(time.Second):
		t.Fatal("no delta arrived before the child exited")
	}
	select {
	case err := <-done:
		t.Fatalf("CompleteStream returned before the delayed result event: %v", err)
	default:
	}
	if err := <-done; err != nil {
		t.Fatalf("CompleteStream: %v", err)
	}
}

// TestDeltaWriterReassemblesSplitLines covers the byte stream: the CLI writes
// chunks, not lines, and may not terminate the last one.
func TestDeltaWriterReassemblesSplitLines(t *testing.T) {
	var deltas []string
	writer := newDeltaWriter(func(delta string) error {
		deltas = append(deltas, delta)
		return nil
	}, nil)
	delta := `{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"part"}}`
	half := len(delta) / 2
	_, _ = writer.Write([]byte(delta[:half]))
	if len(deltas) != 0 {
		t.Fatalf("deltas = %#v, want none before the line is complete", deltas)
	}
	_, _ = writer.Write([]byte(delta[half:] + "\n" + `{"event":"result","result":{"status":"SUCCESS","response":"part"}}`))
	writer.Finish()
	if len(deltas) != 1 || deltas[0] != "part" {
		t.Fatalf("deltas = %#v, want the reassembled fragment", deltas)
	}
}

// TestDeltaWriterIgnoresDiagnostics keeps stderr lines out of the answer: the
// live writer receives both streams.
func TestDeltaWriterIgnoresDiagnostics(t *testing.T) {
	var deltas []string
	writer := newDeltaWriter(func(delta string) error {
		deltas = append(deltas, delta)
		return nil
	}, nil)
	_, _ = writer.Write([]byte("jetski: permission denied\n"))
	_, _ = writer.Write([]byte(`{"event":"step_update","step_update":{"step_type":"agent_response","text_delta":"ok"}}` + "\n"))
	if len(deltas) != 1 || deltas[0] != "ok" {
		t.Fatalf("deltas = %#v, want only the JSON delta", deltas)
	}
}
