package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallHooksCmd(t *testing.T) {
	tmpDir := t.TempDir()

	// Initialize fake git directory
	gitHooksDir := filepath.Join(tmpDir, ".git", "hooks")
	if err := os.MkdirAll(gitHooksDir, 0o755); err != nil {
		t.Fatalf("mkdir .git/hooks: %v", err)
	}

	cmd := newInstallHooksCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--workspace=" + tmpDir})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("cmd.Execute() error: %v", err)
	}

	output := out.String()
	if !bytes.Contains([]byte(output), []byte("✓ Git hooks")) {
		t.Errorf("expected Git hooks in output, got: %s", output)
	}
	if !bytes.Contains([]byte(output), []byte("✓ Agent hooks")) {
		t.Errorf("expected Agent hooks in output, got: %s", output)
	}

	// Verify pre-push exists and is executable
	prePush := filepath.Join(gitHooksDir, "pre-push")
	info, err := os.Stat(prePush)
	if err != nil {
		t.Fatalf("stat pre-push: %v", err)
	}
	if info.Mode()&0o111 == 0 {
		t.Errorf("pre-push not executable: %v", info.Mode())
	}
}
