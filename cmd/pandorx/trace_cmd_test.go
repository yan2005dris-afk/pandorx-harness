package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestTraceCommandSpanAndShow(t *testing.T) {
	t.Setenv("PANDORX_HOME", t.TempDir())
	ws := t.TempDir()

	cmd := traceCommand()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{
		"span",
		"--workspace", ws,
		"--trace-id", "tr-42",
		"--span-id", "sp-1",
		"--kind", "AGENT",
		"--name", "implementer:subtask-1",
		"--status", "OK",
		"--summary", "added migration",
		"--duration-ms", "150",
		"--json",
	})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("trace span: %v", err)
	}
	if !strings.Contains(out.String(), `"trace_id": "tr-42"`) {
		t.Fatalf("unexpected trace span output: %s", out.String())
	}

	out.Reset()
	cmd = traceCommand()
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"show", "tr-42", "--workspace", ws})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("trace show: %v", err)
	}
	if !strings.Contains(out.String(), "implementer:subtask-1") {
		t.Fatalf("unexpected trace show output: %s", out.String())
	}
}
