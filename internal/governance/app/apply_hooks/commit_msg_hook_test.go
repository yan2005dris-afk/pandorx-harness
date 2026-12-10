package apply_hooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestCommitMsgHookBehavior runs the materialized commit-msg script against
// real messages: a commit needs a Risk: line, while git's default merge
// message, reverts and autosquash commits are exempt.
func TestCommitMsgHookBehavior(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not available")
	}

	dir := t.TempDir()
	script := filepath.Join(dir, "commit-msg")
	if err := os.WriteFile(script, []byte(commitMsgHook), 0o755); err != nil {
		t.Fatalf("write hook: %v", err)
	}

	tests := []struct {
		name    string
		message string
		wantOK  bool
	}{
		{"with Risk line", "feat: x\n\nRisk: item 1 (reason)\n", true},
		{"Risk none", "docs: x\n\nRisk: none (documentation)\n", true},
		{"without Risk line", "feat: x\n", false},
		{"git default merge message", "Merge branch 'feat/x' into develop\n", true},
		{"revert", "Revert \"feat: x\"\n", true},
		{"fixup", "fixup! feat: x\n", true},
		{"lowercase merge word is not a merge", "merge stuff without risk\n", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			msgFile := filepath.Join(dir, "MSG")
			if err := os.WriteFile(msgFile, []byte(tc.message), 0o644); err != nil {
				t.Fatalf("write message: %v", err)
			}
			cmd := exec.Command(bash, script, msgFile)
			cmd.Dir = dir // outside any git repo: no MERGE_HEAD involved
			err := cmd.Run()
			if tc.wantOK && err != nil {
				t.Errorf("hook rejected %q: %v", tc.message, err)
			}
			if !tc.wantOK && err == nil {
				t.Errorf("hook accepted %q, want rejection", tc.message)
			}
		})
	}
}
