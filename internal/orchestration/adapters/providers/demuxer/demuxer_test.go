package demuxer_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/demuxer"
)

func TestDemuxer_OpenCodeNDJSON(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "read event",
			input:    `{"type":"read","file":"main.go"}` + "\n",
			expected: "  → Read main.go\n",
		},
		{
			name:     "edit event",
			input:    `{"type":"edit","path":"pkg/service.go"}` + "\n",
			expected: "  ← Edit pkg/service.go\n",
		},
		{
			name:     "grep event",
			input:    `{"type":"grep","text":"func main"}` + "\n",
			expected: "  ✱ Grep func main\n",
		},
		{
			name:     "bash command event",
			input:    `{"type":"bash","command":"go test ./..."}` + "\n",
			expected: "  $ go test ./...\n",
		},
		{
			name:     "tool call object",
			input:    `{"type":"tool_call","call":{"name":"read_file","input":{"path":"config.json"}}}` + "\n",
			expected: "  → Read config.json\n",
		},
		{
			name:     "tool call part format",
			input:    `{"part":{"type":"tool_call","tool":"edit_file","call":{"input":{"file":"README.md"}}}}` + "\n",
			expected: "  ← Edit README.md\n",
		},
		{
			name:     "info text part",
			input:    `{"part":{"type":"text","text":"Scanning repository..."}}` + "\n",
			expected: "  Scanning repository...\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			d := demuxer.New(&buf)
			n, err := d.Write([]byte(tt.input))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if n != len(tt.input) {
				t.Errorf("expected write %d bytes, wrote %d", len(tt.input), n)
			}
			if buf.String() != tt.expected {
				t.Errorf("expected %q, got %q", tt.expected, buf.String())
			}
		})
	}
}

func TestDemuxer_PlainStreamingText(t *testing.T) {
	var buf bytes.Buffer
	d := demuxer.New(&buf)

	stream := "Thinking: planning the refactor\nRunning: make test\nDone.\n"
	_, err := d.Write([]byte(stream))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	out := buf.String()
	if !strings.Contains(out, "💭  planning the refactor") {
		t.Errorf("expected thinking output, got %q", out)
	}
	if !strings.Contains(out, "• Running: make test") {
		t.Errorf("expected running bullet, got %q", out)
	}
	if !strings.Contains(out, "Done.") {
		t.Errorf("expected Done., got %q", out)
	}
}

func TestDemuxer_ChunkBufferingAndFlush(t *testing.T) {
	var buf bytes.Buffer
	d := demuxer.New(&buf)

	// Incomplete line
	_, _ = d.Write([]byte("Step 1: "))
	if buf.Len() != 0 {
		t.Errorf("expected buffer to wait for newline, got %q", buf.String())
	}

	// Complete the line
	_, _ = d.Write([]byte("initializing\n"))
	if !strings.Contains(buf.String(), "Step 1: initializing") {
		t.Errorf("expected completed line, got %q", buf.String())
	}

	// Write without newline then flush
	buf.Reset()
	_, _ = d.Write([]byte("Final summary"))
	if buf.Len() != 0 {
		t.Errorf("expected empty before flush, got %q", buf.String())
	}
	d.Flush()
	if !strings.Contains(buf.String(), "Final summary") {
		t.Errorf("expected output after flush, got %q", buf.String())
	}
}

func TestDemuxer_MalformedJSONFallback(t *testing.T) {
	var buf bytes.Buffer
	d := demuxer.New(&buf)

	raw := "{broken json line\n"
	_, _ = d.Write([]byte(raw))
	if !strings.Contains(buf.String(), "{broken json line") {
		t.Errorf("expected plain text fallback for broken json, got %q", buf.String())
	}
}

// Real OpenCode 1.x events, captured with `opencode run --format json`; the
// bulky metadata of tool events is trimmed, the keys the demuxer reads are
// kept as emitted.
const (
	realStepStart  = `{"type":"step_start","timestamp":1794211524750,"sessionID":"ses_1","part":{"id":"prt_1","type":"step-start"}}`
	realStepFinish = `{"type":"step_finish","timestamp":1794211528499,"sessionID":"ses_1","part":{"id":"prt_2","type":"step-finish","reason":"tool-calls","snapshot":"abc123","cost":0,"tokens":{"input":45465,"output":94,"reasoning":175,"cache":{"read":0,"write":0}}}}`
	realToolRead   = `{"type":"tool_use","sessionID":"ses_1","part":{"type":"tool","tool":"read","state":{"status":"completed","input":{"path":"/work/go.mod"},"output":"module demo"}}}`
	realToolShell  = `{"type":"tool_use","sessionID":"ses_1","part":{"type":"tool","tool":"shell","state":{"status":"completed","input":{"workdir":"/work","command":"echo hi"},"output":"hi\n"}}}`
	realToolGrep   = `{"type":"tool_use","sessionID":"ses_1","part":{"type":"tool","tool":"grep","state":{"status":"completed","input":{"path":"/work/go.mod","pattern":"module"},"output":"Found 1 matches"}}}`
	realToolEdit   = `{"type":"tool_use","sessionID":"ses_1","part":{"type":"tool","tool":"edit","state":{"status":"completed","input":{"filePath":"/work/main.go","oldString":"a","newString":"b"}}}}`
	realText       = `{"type":"text","sessionID":"ses_1","part":{"type":"text","text":"All done."}}`
)

func demux(t *testing.T, input string) string {
	t.Helper()
	var buf bytes.Buffer
	d := demuxer.New(&buf)
	if _, err := d.Write([]byte(input)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	d.Flush()
	return buf.String()
}

// S1: step_start prints nothing.
func TestDemuxer_StepStartIsSilent(t *testing.T) {
	if got := demux(t, realStepStart+"\n"); got != "" {
		t.Errorf("expected no output for step_start, got %q", got)
	}
}

// S2: step_finish prints one summary line with a counter and compact tokens.
func TestDemuxer_StepFinishPrintsOneSummaryLine(t *testing.T) {
	second := strings.Replace(realStepFinish, `"input":45465,"output":94`, `"input":61953,"output":100`, 1)
	noTokens := `{"type":"step_finish","part":{"type":"step-finish","reason":"stop"}}`
	got := demux(t, realStepFinish+"\n"+second+"\n"+noTokens+"\n")
	want := "● step 1 done · 45.4k in / 94 out\n" +
		"● step 2 done · 61.9k in / 100 out\n" +
		"● step 3 done · 0 in / 0 out\n"
	if got != want {
		t.Errorf("expected %q, got %q", want, got)
	}
	for _, leaked := range []string{"abc123", "cost", "snapshot", "{"} {
		if strings.Contains(got, leaked) {
			t.Errorf("summary must not leak %q, got %q", leaked, got)
		}
	}
}

// S3: tool lines carry their target, read from part.state.input.
func TestDemuxer_ToolLinesCarryTheirTarget(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"read path", realToolRead, "  → Read /work/go.mod\n"},
		{"shell command", realToolShell, "  $ echo hi\n"},
		{"grep prefers the pattern over the path", realToolGrep, "  ✱ Grep module\n"},
		{"edit filePath", realToolEdit, "  ← Edit /work/main.go\n"},
		{"read without input has no trailing space", `{"type":"tool_use","part":{"type":"tool","tool":"read","state":{"status":"running"}}}`, "  → Read\n"},
		{"unknown tool keeps its name and target", `{"type":"tool_use","part":{"type":"tool","tool":"webfetch","state":{"input":{"url":"https://example.com"}}}}`, "  • [webfetch] https://example.com\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := demux(t, tt.input+"\n"); got != tt.want {
				t.Errorf("expected %q, got %q", tt.want, got)
			}
		})
	}
}

// S4: unknown events and malformed JSON degrade to dimmed text, never raw JSON.
func TestDemuxer_UnknownAndMalformedLinesAreDimmed(t *testing.T) {
	const dimOn, dimOff = "\x1b[2m", "\x1b[0m"
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"unknown type", `{"type":"session_status","sessionID":"ses_1","part":{"id":"x"}}`, "  " + dimOn + "· session_status" + dimOff + "\n"},
		{"malformed json", `{"type":"tool_use","part":{broken}`, "  " + dimOn + "· unreadable event" + dimOff + "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := demux(t, tt.input+"\n")
			if got != tt.want {
				t.Errorf("expected %q, got %q", tt.want, got)
			}
			if strings.Contains(got, `{"`) || strings.Contains(got, "sessionID") {
				t.Errorf("raw JSON leaked: %q", got)
			}
		})
	}
}

// S1-S4 together: a whole stage never shows raw JSON and keeps one line per
// tool and one per finished step.
func TestDemuxer_WholeStageHasACleanTimeline(t *testing.T) {
	stage := strings.Join([]string{realStepStart, realToolRead, realStepFinish, realStepStart, realToolShell, realToolGrep, realStepFinish, realText}, "\n") + "\n"
	got := demux(t, stage)
	want := "  → Read /work/go.mod\n" +
		"● step 1 done · 45.4k in / 94 out\n" +
		"  $ echo hi\n" +
		"  ✱ Grep module\n" +
		"● step 2 done · 45.4k in / 94 out\n" +
		"  All done.\n"
	if got != want {
		t.Errorf("expected %q, got %q", want, got)
	}
}

// A tool line is written as soon as its newline arrives, not at the end.
func TestDemuxer_ToolLinesStreamLive(t *testing.T) {
	var buf bytes.Buffer
	d := demuxer.New(&buf)
	_, _ = d.Write([]byte(realToolRead + "\n"))
	if buf.String() != "  → Read /work/go.mod\n" {
		t.Fatalf("expected the tool line before any later event, got %q", buf.String())
	}
}
