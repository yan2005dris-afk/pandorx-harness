package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSetupNativeAgentChoicesListsHostSubagents(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	dir := filepath.Join(home, ".claude", "agents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"senior-dev.md", "reviewer.md", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c := &setupConfig{home: home}
	got := c.NativeAgentChoices("claude")
	if !slices.Contains(got, "senior-dev") || !slices.Contains(got, "reviewer") || slices.Contains(got, "notes") {
		t.Fatalf("choices = %v", got)
	}
	if !slices.IsSorted(got) {
		t.Fatalf("choices must be sorted: %v", got)
	}
	if got := c.NativeAgentChoices("no-such-host"); len(got) != 0 {
		t.Fatalf("unknown host choices = %v", got)
	}
	if hosts := c.NativeAgentHosts(); !slices.Contains(hosts, "claude") || !slices.Contains(hosts, "codex") {
		t.Fatalf("hosts = %v", hosts)
	}
}
