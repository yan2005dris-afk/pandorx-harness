package antigravity

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"sync"
)

type liveWriter struct {
	mu      sync.Mutex
	out     io.Writer
	pending bytes.Buffer
	// midLine is true when the last byte written to out was not a newline.
	midLine bool
}

type liveEvent struct {
	Event      string `json:"event"`
	StepUpdate struct {
		StepType  string `json:"step_type"`
		TextDelta string `json:"text_delta"`
	} `json:"step_update"`
}

func newLiveWriter(out io.Writer) *liveWriter {
	if out == nil {
		return nil
	}
	return &liveWriter{out: out}
}

func (w *liveWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if _, err := w.pending.Write(p); err != nil {
		return 0, err
	}
	for {
		data := w.pending.Bytes()
		index := bytes.IndexByte(data, '\n')
		if index < 0 {
			break
		}
		line := strings.TrimSuffix(string(w.pending.Next(index+1)), "\n")
		line = strings.TrimSuffix(line, "\r")
		if err := w.forward(line); err != nil {
			return len(p), err
		}
	}
	return len(p), nil
}

func (w *liveWriter) Flush() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pending.Len() == 0 {
		return nil
	}
	line := strings.TrimSuffix(w.pending.String(), "\r")
	w.pending.Reset()
	return w.forward(line)
}

func (w *liveWriter) forward(line string) error {
	var event liveEvent
	if err := json.Unmarshal([]byte(line), &event); err == nil && event.Event != "" {
		switch event.Event {
		case "init":
			return nil
		case "step_update":
			if event.StepUpdate.StepType == "agent_response" && event.StepUpdate.TextDelta != "" {
				// Deltas are arbitrary fragments (they may split words), so
				// they are forwarded verbatim and never terminated here.
				return w.emit(event.StepUpdate.TextDelta)
			}
			return nil
		case "result":
			if !w.midLine {
				return nil
			}
			return w.emit("\n")
		}
	}
	if line == "" {
		return nil
	}
	if w.midLine {
		line = "\n" + line
	}
	return w.emit(line + "\n")
}

func (w *liveWriter) emit(text string) error {
	if text == "" {
		return nil
	}
	if _, err := io.WriteString(w.out, text); err != nil {
		return err
	}
	w.midLine = !strings.HasSuffix(text, "\n")
	return nil
}
