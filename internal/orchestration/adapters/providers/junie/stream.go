package junie

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// streamEvent is one line of `junie --output-format json-stream` (captured
// from Junie 26.11.4 in testdata/): a session, its steps, then the result.
type streamEvent struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionId"`
	Name      string `json:"name"`
	Details   string `json:"details"`
	Output    string `json:"output"`
	Result    string `json:"result"`
	Status    string `json:"status"`
	LLMUsage  []struct {
		Cost         *float64 `json:"cost"`
		InputTokens  *int     `json:"inputTokens"`
		OutputTokens *int     `json:"outputTokens"`
	} `json:"llmUsage"`
}

// parseStream reads the final answer, the session and the usage from a
// json-stream run. Usage is measured only when llmUsage reports it.
func parseStream(stdout, reqSessionID string) (run_flow.ProviderResponse, error) {
	var result *streamEvent
	sessionID := ""
	sc := bufio.NewScanner(strings.NewReader(stdout))
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for sc.Scan() {
		var ev streamEvent
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue // banners and non-JSON noise
		}
		switch ev.Type {
		case "session":
			sessionID = strings.TrimSpace(ev.SessionID)
		case "result":
			ev := ev
			result = &ev
		}
	}
	if err := sc.Err(); err != nil {
		return run_flow.ProviderResponse{}, fmt.Errorf("junie: read json-stream: %w", err)
	}
	if result == nil {
		return run_flow.ProviderResponse{}, errors.New("junie: json-stream ended without a result event")
	}
	if status := strings.ToLower(strings.TrimSpace(result.Status)); status != "" && status != "completed" {
		return run_flow.ProviderResponse{}, fmt.Errorf("junie: run ended with status %q: %s", result.Status, strings.TrimSpace(result.Result))
	}
	if sessionID == "" {
		sessionID = strings.TrimSpace(reqSessionID)
	}
	resp := run_flow.ProviderResponse{
		Output:         result.Result,
		SessionID:      sessionID,
		SessionResumed: strings.TrimSpace(reqSessionID) != "",
	}
	var measuredIn, measuredOut, measuredCost bool
	for _, u := range result.LLMUsage {
		if u.InputTokens != nil {
			resp.TokensIn += *u.InputTokens
			measuredIn = true
		}
		if u.OutputTokens != nil {
			resp.TokensOut += *u.OutputTokens
			measuredOut = true
		}
		if u.Cost != nil {
			resp.CostUSD += *u.Cost
			measuredCost = true
		}
	}
	resp.TokensInMeasured, resp.TokensOutMeasured, resp.CostMeasured = ptr(measuredIn), ptr(measuredOut), ptr(measuredCost)
	return resp, nil
}

// streamWriter turns json-stream lines into readable live activity as they
// arrive, so the job log shows what Junie is doing while it works.
type streamWriter struct {
	mu      sync.Mutex
	out     io.Writer
	pending bytes.Buffer
}

func newStreamWriter(out io.Writer) *streamWriter { return &streamWriter{out: out} }

func (w *streamWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pending.Write(p)
	for {
		i := bytes.IndexByte(w.pending.Bytes(), '\n')
		if i < 0 {
			return len(p), nil
		}
		w.forward(strings.TrimRight(string(w.pending.Next(i+1)), "\r\n"))
	}
}

// Flush forwards a last line without a trailing newline.
func (w *streamWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pending.Len() > 0 {
		w.forward(strings.TrimSpace(w.pending.String()))
		w.pending.Reset()
	}
}

func (w *streamWriter) forward(line string) {
	if strings.TrimSpace(line) == "" {
		return
	}
	var ev streamEvent
	if json.Unmarshal([]byte(line), &ev) != nil || ev.Type == "" {
		// Only Junie's own events are shown. cliexec also tees stderr here,
		// and startup diagnostics there may carry credentials.
		return
	}
	switch ev.Type {
	case "session":
		_, _ = fmt.Fprintf(w.out, "junie: sesión %s\n", ev.SessionID)
	case "step":
		_, _ = fmt.Fprintf(w.out, "▸ %s", ev.Name)
		if detail := firstLine(ev.Details, 160); detail != "" {
			_, _ = fmt.Fprintf(w.out, " — %s", detail)
		}
		_, _ = fmt.Fprintln(w.out)
	case "result":
		_, _ = fmt.Fprintf(w.out, "junie: %s\n", strings.TrimSpace(ev.Status))
	}
}

func firstLine(s string, limit int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > limit {
		s = string(r[:limit]) + "…"
	}
	return s
}
