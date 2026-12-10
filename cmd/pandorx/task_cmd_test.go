package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestTaskCommandCreateSubtaskAndShow(t *testing.T) {
	t.Setenv("PANDORX_HOME", t.TempDir())
	ws := t.TempDir()

	run := func(args ...string) string {
		t.Helper()
		cmd := taskCommand()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("task %v: %v", args, err)
		}
		return out.String()
	}

	out := run("create", "--workspace", ws, "--slug", "board-demo", "--title", "Board Demo", "--status", "progress")
	if !strings.Contains(out, "board-demo [progress]") {
		t.Fatalf("unexpected create output: %s", out)
	}

	run("subtask", "--workspace", ws, "--slug", "board-demo", "--seq", "1", "--title", "Add schema", "--status", "done")

	showOut := run("show", "board-demo", "--workspace", ws)
	if !strings.Contains(showOut, "1. [done] Add schema (implementer)") {
		t.Fatalf("unexpected show output: %s", showOut)
	}

	exportOut := run("export-pdd", "--workspace", ws, "--slug", "board-demo", "--json")
	if !strings.Contains(exportOut, "pdd/progress/board-demo.md") {
		t.Fatalf("unexpected export-pdd output: %s", exportOut)
	}
}
