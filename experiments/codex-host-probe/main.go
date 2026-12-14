package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

const maxFrame = 1 << 20

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type server struct {
	out        *writer
	eventFile  string
	notifyFile string
	logFile    io.Writer
	started    time.Time
	requests   atomic.Int64
	pending    atomic.Bool
}

type writer struct {
	mu  sync.Mutex
	out io.Writer
}

func main() {
	eventFile := flag.String("event-file", "", "temporary file whose contents release wait_for_probe_event")
	notifyFile := flag.String("notify-file", "", "temporary file that asks the probe to send one idle notification")
	logPath := flag.String("log-file", "", "temporary JSONL diagnostic log")
	flag.Parse()
	s := &server{out: &writer{out: os.Stdout}, eventFile: *eventFile, notifyFile: *notifyFile, started: time.Now().UTC()}
	if *logPath != "" {
		f, err := os.OpenFile(*logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			fmt.Fprintln(os.Stderr, "probe log open failed:", err)
			os.Exit(1)
		}
		defer f.Close()
		s.logFile = f
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if *notifyFile != "" {
		go s.watchIdleNotification(ctx)
	}
	if err := s.serve(os.Stdin); err != nil && !errors.Is(err, io.EOF) {
		s.log("serve_error", map[string]any{"error": err.Error()})
		os.Exit(1)
	}
}

func (s *server) serve(input io.Reader) error {
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), maxFrame+1)
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		if len(line) > maxFrame {
			return errors.New("MCP frame exceeds 1 MiB")
		}
		var req request
		if err := json.Unmarshal(line, &req); err != nil {
			s.log("invalid_frame", map[string]any{"error": err.Error()})
			continue
		}
		if len(req.ID) == 0 {
			s.log("notification", map[string]any{"method": req.Method})
			continue
		}
		s.requests.Add(1)
		if err := s.handle(req); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func (s *server) handle(req request) error {
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		return s.out.write(response{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{
			"protocolVersion": params.ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]string{"name": "pandorx-codex-host-probe", "version": "0.1.0"},
		}})
	case "ping":
		return s.out.write(response{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}})
	case "tools/list":
		return s.out.write(response{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": []any{
			map[string]any{"name": "probe_state", "description": "Return this probe process PID, start time, and request count.", "inputSchema": objectSchema()},
			map[string]any{"name": "wait_for_probe_event", "description": "Wait up to timeout_ms for a synthetic event file, then return its contents.", "inputSchema": map[string]any{
				"type": "object", "properties": map[string]any{"timeout_ms": map[string]any{"type": "integer", "minimum": 1000, "maximum": 60000}}, "required": []string{"timeout_ms"},
			}},
		}}})
	case "tools/call":
		return s.callTool(req)
	default:
		return s.out.write(response{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32601, Message: "method not found"}})
	}
}

func (s *server) callTool(req request) error {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return s.out.write(response{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid params"}})
	}
	s.log("tool_call", map[string]any{"name": params.Name})
	switch params.Name {
	case "probe_state":
		return s.toolResult(req.ID, map[string]any{"pid": os.Getpid(), "started_at": s.started, "requests": s.requests.Load()})
	case "wait_for_probe_event":
		var args struct {
			TimeoutMS int `json:"timeout_ms"`
		}
		if err := json.Unmarshal(params.Arguments, &args); err != nil || args.TimeoutMS < 1000 || args.TimeoutMS > 60000 {
			return s.toolResult(req.ID, map[string]any{"error": "timeout_ms must be between 1000 and 60000"})
		}
		if s.eventFile == "" {
			return s.toolResult(req.ID, map[string]any{"error": "probe started without --event-file"})
		}
		s.pending.Store(true)
		defer s.pending.Store(false)
		s.log("wait_started", map[string]any{"timeout_ms": args.TimeoutMS})
		deadline := time.Now().Add(time.Duration(args.TimeoutMS) * time.Millisecond)
		for time.Now().Before(deadline) {
			data, err := os.ReadFile(s.eventFile)
			if err == nil {
				s.log("wait_event_received", map[string]any{"payload": string(data)})
				if removeErr := os.Remove(s.eventFile); removeErr != nil {
					s.log("event_trigger_cleanup_error", map[string]any{"error": removeErr.Error()})
				}
				return s.toolResult(req.ID, map[string]any{"event": string(data), "pid": os.Getpid(), "received_at": time.Now().UTC()})
			}
			if !errors.Is(err, os.ErrNotExist) {
				return s.toolResult(req.ID, map[string]any{"error": err.Error()})
			}
			time.Sleep(50 * time.Millisecond)
		}
		s.log("wait_timeout", map[string]any{"timeout_ms": args.TimeoutMS})
		return s.toolResult(req.ID, map[string]any{"error": "timed out waiting for probe event", "pid": os.Getpid()})
	default:
		return s.out.write(response{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "unknown tool"}})
	}
}

func (s *server) watchIdleNotification(ctx context.Context) {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := os.Stat(s.notifyFile); err != nil {
				continue
			}
			if s.pending.Load() {
				continue
			}
			if err := s.out.write(map[string]any{"jsonrpc": "2.0", "method": "notifications/message", "params": map[string]any{
				"level": "info", "logger": "pandorx-codex-host-probe", "data": map[string]any{"event": "idle_probe", "pid": os.Getpid(), "nonce": s.started.UnixNano()},
			}}); err != nil {
				s.log("notification_error", map[string]any{"error": err.Error()})
				return
			}
			if err := os.Remove(s.notifyFile); err != nil {
				s.log("notification_trigger_cleanup_error", map[string]any{"error": err.Error()})
			}
			s.log("idle_notification_sent", map[string]any{"pid": os.Getpid()})
		}
	}
}

func (s *server) toolResult(id json.RawMessage, value any) error {
	text, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.out.write(response{JSONRPC: "2.0", ID: id, Result: map[string]any{"content": []any{map[string]string{"type": "text", "text": string(text)}}, "isError": false}})
}

func objectSchema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{}}
}

func (s *server) log(event string, fields map[string]any) {
	fields["event"], fields["pid"], fields["time"] = event, os.Getpid(), time.Now().UTC()
	data, err := json.Marshal(fields)
	if err == nil {
		_, _ = fmt.Fprintln(os.Stderr, string(data))
		if s.logFile != nil {
			_, _ = fmt.Fprintln(s.logFile, string(data))
		}
	}
}

func (w *writer) write(value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	w.mu.Lock()
	defer w.mu.Unlock()
	n, err := w.out.Write(data)
	if err != nil {
		return err
	}
	if n != len(data) {
		return io.ErrShortWrite
	}
	return nil
}
