package antigravity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
)

type promptMessage struct {
	Event   string `json:"event"`
	Message struct {
		Content string `json:"content"`
	} `json:"message"`
}

func encodePrompt(prompt string) (string, error) {
	message := promptMessage{Event: "user"}
	message.Message.Content = prompt
	encoded, err := json.Marshal(message)
	if err != nil {
		return "", err
	}
	return string(encoded) + "\n", nil
}

type resultEnvelope struct {
	ConversationID string  `json:"conversation_id"`
	Status         string  `json:"status"`
	Response       *string `json:"response"`
	Usage          struct {
		InputTokens  *int `json:"input_tokens"`
		OutputTokens *int `json:"output_tokens"`
	} `json:"usage"`
}

func (r *resultEnvelope) isResult() bool {
	return r != nil && (r.Status != "" || r.Response != nil)
}

type outputEvent struct {
	Event      string          `json:"event"`
	Result     *resultEnvelope `json:"result"`
	StepUpdate struct {
		StepType  string `json:"step_type"`
		TextDelta string `json:"text_delta"`
	} `json:"step_update"`
}

// parseResult accepts both the current stream-json event sequence and the
// earlier single-object JSON envelope captured by supported agy versions.
// Plain-text output remains available for compatibility with older CLI builds.
func parseResult(output string) (*resultEnvelope, bool, error) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return nil, false, nil
	}

	var direct resultEnvelope
	if err := json.Unmarshal([]byte(trimmed), &direct); err == nil && direct.isResult() {
		return &direct, true, nil
	}
	if !strings.HasPrefix(trimmed, "{") {
		return nil, false, nil
	}

	decoder := json.NewDecoder(strings.NewReader(output))
	var result *resultEnvelope
	sawEvent := false
	for {
		var event outputEvent
		err := decoder.Decode(&event)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, true, fmt.Errorf("antigravity: decode stream-json output: %w", err)
		}
		sawEvent = true
		if event.Event == "result" && event.Result.isResult() {
			result = event.Result
		}
	}
	if result != nil {
		return result, true, nil
	}
	if sawEvent {
		return nil, true, fmt.Errorf("antigravity: stream-json output ended without a result event")
	}
	return nil, false, nil
}

// deltaWriter is the io.Writer a streaming run tees agy's output into: it
// reassembles the NDJSON lines, forwards the agent_response text deltas to the
// consumer and remembers the first consumer error, cancelling the run once.
// Thinking fragments, tool activity and the final result event are not
// forwarded: the result repeats the answer the deltas already delivered.
type deltaWriter struct {
	onDelta func(string) error
	cancel  context.CancelFunc
	pending bytes.Buffer

	mu       sync.Mutex
	deltaErr error
}

func newDeltaWriter(onDelta func(string) error, cancel context.CancelFunc) *deltaWriter {
	return &deltaWriter{onDelta: onDelta, cancel: cancel}
}

// Write consumes what the CLI wrote and never fails the pipe: a rejected
// delta is remembered and the run cancelled, so the failure surfaces once.
func (w *deltaWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	_, _ = w.pending.Write(p)
	for {
		index := bytes.IndexByte(w.pending.Bytes(), '\n')
		if index < 0 {
			break
		}
		w.consume(string(w.pending.Next(index + 1)))
	}
	return len(p), nil
}

// Finish consumes the last line when the CLI did not terminate it with a
// newline.
func (w *deltaWriter) Finish() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pending.Len() == 0 {
		return
	}
	line := w.pending.String()
	w.pending.Reset()
	w.consume(line)
}

// consume parses one line. Lines that are not JSON are diagnostics the CLI
// wrote to stderr: they are not deltas, and the run's error carries them.
func (w *deltaWriter) consume(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	var event outputEvent
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		return
	}
	if event.Event != "step_update" || event.StepUpdate.StepType != "agent_response" {
		return
	}
	w.emit(event.StepUpdate.TextDelta)
}

// emit forwards one delta unless the consumer already failed.
func (w *deltaWriter) emit(text string) {
	if text == "" || w.deltaErr != nil {
		return
	}
	if err := w.onDelta(text); err != nil {
		w.deltaErr = err
		if w.cancel != nil {
			w.cancel()
		}
	}
}

// DeltaError returns the first error the consumer returned.
func (w *deltaWriter) DeltaError() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.deltaErr
}
