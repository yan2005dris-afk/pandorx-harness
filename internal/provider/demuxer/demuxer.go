// Package demuxer provides live activity formatting and demuxing for agent output streams.
package demuxer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

const (
	// dimOn and dimOff wrap the lines the demuxer cannot interpret, so they
	// stay visible without competing with the activity timeline.
	dimOn  = "\x1b[2m"
	dimOff = "\x1b[0m"

	// maxTargetRunes bounds one tool target so a long command or query keeps
	// the timeline on one line.
	maxTargetRunes = 160
	// maxLabelRunes bounds the event type shown for an unknown event.
	maxLabelRunes = 40
)

// Demuxer wraps an underlying io.Writer and decodes structured agent events (e.g. OpenCode NDJSON)
// or streams plain text into readable, formatted live terminal updates.
type Demuxer struct {
	mu  sync.Mutex
	out io.Writer
	buf bytes.Buffer

	steps int // finished steps announced so far in this stage
}

// New creates a new Demuxer targeting out.
func New(out io.Writer) *Demuxer {
	return &Demuxer{
		out: out,
	}
}

// Write processes incoming chunks, buffering incomplete lines and dispatching formatted lines.
func (d *Demuxer) Write(p []byte) (n int, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.out == nil {
		return len(p), nil
	}

	d.buf.Write(p)
	for {
		line, err := d.buf.ReadString('\n')
		if err != nil {
			// Incomplete line remains in d.buf
			d.buf.WriteString(line)
			break
		}

		cleanLine := strings.TrimRight(line, "\r\n")
		if cleanLine == "" {
			continue
		}

		d.handleLine(cleanLine)
	}

	return len(p), nil
}

// Flush outputs any remaining text in the buffer.
func (d *Demuxer) Flush() {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.buf.Len() > 0 && d.out != nil {
		rem := strings.TrimRight(d.buf.String(), "\r\n")
		d.buf.Reset()
		if rem != "" {
			d.handleLine(rem)
		}
	}
}

// handleLine routes one complete line. A line that looks like a JSON object
// never reaches the terminal as raw JSON: it is either interpreted or shown as
// a dimmed placeholder. The raw bytes stay available in the buffered capture.
func (d *Demuxer) handleLine(line string) {
	if d.isJSON(line) {
		if !d.handleJSON(line) {
			d.dim("unreadable event")
		}
		return
	}
	d.handleText(line)
}

func (d *Demuxer) isJSON(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}")
}

type openCodeEvent struct {
	Type    string        `json:"type"`
	Text    string        `json:"text"`
	Output  string        `json:"output"`
	Call    *openCodeCall `json:"call"`
	Tool    string        `json:"tool"`
	Command string        `json:"command"`
	File    string        `json:"file"`
	Path    string        `json:"path"`
	Part    struct {
		Type string        `json:"type"`
		Text string        `json:"text"`
		Tool string        `json:"tool"`
		Call *openCodeCall `json:"call"`
		// State carries the input of a tool_use event as OpenCode emits it.
		State struct {
			Input json.RawMessage `json:"input"`
		} `json:"state"`
		// Tokens is the usage reported by a step_finish event.
		Tokens struct {
			Input  int `json:"input"`
			Output int `json:"output"`
		} `json:"tokens"`
	} `json:"part"`
}

type openCodeCall struct {
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

func (d *Demuxer) handleJSON(line string) bool {
	var evt openCodeEvent
	if err := json.Unmarshal([]byte(line), &evt); err != nil {
		return false
	}

	// 0. Step boundaries: a step starts silently and is announced once, when it
	// finishes, with its token usage.
	switch evt.Type {
	case "step_start":
		return true
	case "step_finish":
		d.steps++
		fmt.Fprintf(d.out, "● step %d done · %s in / %s out\n", d.steps,
			compactTokens(evt.Part.Tokens.Input), compactTokens(evt.Part.Tokens.Output))
		return true
	}

	// 1. Tool call detection
	toolName := evt.Tool
	if toolName == "" {
		toolName = evt.Part.Tool
	}
	var call *openCodeCall = evt.Call
	if call == nil {
		call = evt.Part.Call
	}
	if call != nil && toolName == "" {
		toolName = call.Name
	}

	if toolName != "" || call != nil {
		d.formatToolCall(toolName, call, evt)
		return true
	}

	// 2. Direct event type
	switch evt.Type {
	case "tool_call", "tool_use":
		d.formatToolCall(evt.Tool, evt.Call, evt)
		return true
	case "read", "read_file":
		d.emit("  → Read", firstNonEmpty(evt.File, evt.Path))
		return true
	case "write", "edit", "edit_file":
		d.emit("  ← Edit", firstNonEmpty(evt.File, evt.Path))
		return true
	case "grep", "search":
		d.emit("  ✱ Grep", evt.Text)
		return true
	case "bash", "exec":
		d.emit("  $", firstNonEmpty(evt.Command, evt.Text))
		return true
	}

	// 3. Informational text in part or output
	text := firstNonEmpty(evt.Part.Text, evt.Text, evt.Output)
	if text != "" {
		// If it's a long output, don't spam, print single line or summary
		clean := strings.TrimSpace(text)
		if clean != "" {
			fmt.Fprintf(d.out, "  %s\n", clean)
		}
		return true
	}

	// 4. A well-formed event the demuxer does not know: say its type, dimmed,
	// instead of dumping its JSON.
	label := sanitizeLabel(firstNonEmpty(evt.Type, evt.Part.Type))
	if label == "" {
		label = "event"
	}
	d.dim(label)
	return true
}

func (d *Demuxer) formatToolCall(tool string, call *openCodeCall, evt openCodeEvent) {
	name := strings.ToLower(strings.TrimSpace(tool))
	if call != nil && name == "" {
		name = strings.ToLower(strings.TrimSpace(call.Name))
	}

	// The input of a call lives in call.input for the generic shape and in
	// part.state.input for OpenCode tool_use events.
	var input json.RawMessage
	if call != nil {
		input = call.Input
	}
	if len(input) == 0 {
		input = evt.Part.State.Input
	}
	target := targetFromInput(name, input)
	if target == "" {
		target = firstNonEmpty(evt.File, evt.Path, evt.Command, evt.Text)
	}
	target = oneLine(target, maxTargetRunes)

	switch {
	case strings.Contains(name, "read"):
		d.emit("  → Read", target)
	case strings.Contains(name, "edit") || strings.Contains(name, "write"):
		d.emit("  ← Edit", target)
	case strings.Contains(name, "grep") || strings.Contains(name, "search") || strings.Contains(name, "find"):
		d.emit("  ✱ Grep", target)
	case strings.Contains(name, "bash") || strings.Contains(name, "shell") || strings.Contains(name, "exec") || strings.Contains(name, "run"):
		d.emit("  $", target)
	default:
		d.emit("  • ["+name+"]", target)
	}
}

// targetFromInput picks what a tool acted on from its input object. The key
// order depends on the tool: a search is about its pattern more than the path
// it scans, and a shell call is about its command.
func targetFromInput(name string, raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var input map[string]interface{}
	if err := json.Unmarshal(raw, &input); err != nil {
		return ""
	}

	keys := []string{"path", "file", "filename", "filepath", "filePath", "file_path", "query", "pattern", "command", "cmd", "url"}
	switch {
	case strings.Contains(name, "grep") || strings.Contains(name, "search") || strings.Contains(name, "find"):
		keys = []string{"pattern", "query", "path", "file", "filePath", "file_path"}
	case strings.Contains(name, "bash") || strings.Contains(name, "shell") || strings.Contains(name, "exec"):
		keys = []string{"command", "cmd"}
	}
	for _, k := range keys {
		if str, ok := input[k].(string); ok && strings.TrimSpace(str) != "" {
			return str
		}
	}
	return ""
}

// emit writes one timeline line: the prefix and, when there is one, its target.
func (d *Demuxer) emit(prefix, target string) {
	fmt.Fprintln(d.out, strings.TrimRight(prefix+" "+target, " "))
}

// dim writes a line the demuxer could not interpret, dimmed.
func (d *Demuxer) dim(label string) {
	fmt.Fprintf(d.out, "  %s· %s%s\n", dimOn, label, dimOff)
}

// compactTokens renders a token count the way a person reads it: 61953 is
// 61.9k. The decimal is truncated, not rounded, so a count never reads higher
// than it is.
func compactTokens(n int) string {
	if n < 1000 {
		return strconv.Itoa(n)
	}
	return fmt.Sprintf("%d.%dk", n/1000, (n%1000)/100)
}

// oneLine collapses a value to a single bounded line.
func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		return string(r[:max-1]) + "…"
	}
	return s
}

// sanitizeLabel keeps an event type printable and short: it comes from the
// agent's output and is written to the terminal.
func sanitizeLabel(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > maxLabelRunes {
		return string(r[:maxLabelRunes])
	}
	return s
}

func (d *Demuxer) handleText(line string) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return
	}

	// Filter common ANSI/CLI progress noise or highlight interesting prefixes
	switch {
	case strings.HasPrefix(trimmed, "Running:"), strings.HasPrefix(trimmed, "Step:"):
		fmt.Fprintf(d.out, "  • %s\n", trimmed)
	case strings.HasPrefix(trimmed, "Thinking:"):
		fmt.Fprintf(d.out, "  💭 %s\n", strings.TrimPrefix(trimmed, "Thinking:"))
	default:
		fmt.Fprintf(d.out, "  %s\n", trimmed)
	}
}

func firstNonEmpty(items ...string) string {
	for _, it := range items {
		if s := strings.TrimSpace(it); s != "" {
			return s
		}
	}
	return ""
}
