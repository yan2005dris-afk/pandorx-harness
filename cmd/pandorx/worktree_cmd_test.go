package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorktreeGCRemovesOnlyOrphans(t *testing.T) {
	base := t.TempDir()
	t.Setenv("PANDORX_WORKTREE_DIR", base)
	orphan := filepath.Join(base, "orphan")
	if err := os.MkdirAll(orphan, 0o755); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(t.TempDir(), "repo", ".git", "worktrees", "orphan")
	if err := os.WriteFile(filepath.Join(orphan, ".git"), []byte("gitdir: "+gone+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		args       []string
		want       string
		stillThere bool
	}{
		{[]string{"gc", "--dry-run"}, "would remove 1 orphan worktree", true},
		{[]string{"gc"}, "removed 1 orphan worktree", false},
	} {
		var out bytes.Buffer
		cmd := newWorktreeCmd()
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(tc.args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("%v: %v", tc.args, err)
		}
		if !strings.Contains(out.String(), tc.want) {
			t.Fatalf("%v output = %q, want %q", tc.args, out.String(), tc.want)
		}
		if _, err := os.Stat(orphan); (err == nil) != tc.stillThere {
			t.Fatalf("%v: orphan present = %t, want %t", tc.args, err == nil, tc.stillThere)
		}
	}
}
