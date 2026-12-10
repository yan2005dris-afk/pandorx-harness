package apply_hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestOptionsValidate covers the validation rules of Options.
func TestOptionsValidate(t *testing.T) {
	tests := []struct {
		name    string
		opts    Options
		wantErr string
	}{
		{
			name:    "empty workspace fails",
			opts:    Options{InstallGit: true},
			wantErr: "workspace is required",
		},
		{
			name:    "no git and no agents fails",
			opts:    Options{Workspace: "/tmp/ws"},
			wantErr: "at least one of --git or --agents",
		},
		{
			name: "git only is valid",
			opts: Options{Workspace: "/tmp/ws", InstallGit: true},
		},
		{
			name: "agents only is valid",
			opts: Options{Workspace: "/tmp/ws", InstallAgents: true},
		},
		{
			name: "both git and agents is valid",
			opts: Options{Workspace: "/tmp/ws", InstallGit: true, InstallAgents: true},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.opts.Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("Validate() error = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatal("Validate() error = nil, want error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Validate() error = %q, want substring %q", err.Error(), tt.wantErr)
			}
		})
	}
}

// TestInstallGitHooks verifies that pre-push and commit-msg hooks are
// created with correct permissions and content.
func TestInstallGitHooks(t *testing.T) {
	tmp := t.TempDir()

	// Create .git/hooks directory to simulate a git repo.
	hooksDir := filepath.Join(tmp, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0755); err != nil {
		t.Fatal(err)
	}

	svc := NewService()
	res, err := svc.Install(Options{
		Workspace:  tmp,
		InstallGit: true,
	})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if !res.GitHooksInstalled {
		t.Error("GitHooksInstalled = false, want true")
	}

	// Check pre-push hook.
	prePushPath := filepath.Join(hooksDir, "pre-push")
	info, err := os.Stat(prePushPath)
	if err != nil {
		t.Fatalf("stat pre-push: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0755 {
		t.Errorf("pre-push permissions = %o, want 0755", perm)
	}
	content, err := os.ReadFile(prePushPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "# BEGIN PANDORX HOOK") {
		t.Error("pre-push missing BEGIN marker")
	}
	if !strings.Contains(string(content), "main") {
		t.Error("pre-push missing main branch guard")
	}
	if !strings.Contains(string(content), "develop") {
		t.Error("pre-push missing develop branch guard")
	}
	if !strings.Contains(string(content), "go test") {
		t.Error("pre-push missing go test gate")
	}
	if !strings.Contains(string(content), "go vet") {
		t.Error("pre-push missing go vet gate")
	}

	// Check commit-msg hook.
	commitMsgPath := filepath.Join(hooksDir, "commit-msg")
	info, err = os.Stat(commitMsgPath)
	if err != nil {
		t.Fatalf("stat commit-msg: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0755 {
		t.Errorf("commit-msg permissions = %o, want 0755", perm)
	}
	content, err = os.ReadFile(commitMsgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "Risk:") {
		t.Error("commit-msg missing Risk: validation")
	}
}

// TestInstallGitHooks_NotGitRepo verifies the fail-safe behavior when
// the workspace is not a git repository.
func TestInstallGitHooks_NotGitRepo(t *testing.T) {
	tmp := t.TempDir()
	// Do NOT create .git/hooks — simulate non-git workspace.

	svc := NewService()
	res, err := svc.Install(Options{
		Workspace:  tmp,
		InstallGit: true,
	})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if res.GitHooksInstalled {
		t.Error("GitHooksInstalled = true, want false (not a git repo)")
	}
	if len(res.Warnings) == 0 {
		t.Error("expected a warning about non-git repo")
	}
	if !strings.Contains(res.Warnings[0], "not a git repository") {
		t.Errorf("warning = %q, want mention of git repository", res.Warnings[0])
	}
}

// TestInstallGitHooks_Idempotent verifies that running Install twice
// produces the same result without errors.
func TestInstallGitHooks_Idempotent(t *testing.T) {
	tmp := t.TempDir()
	hooksDir := filepath.Join(tmp, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0755); err != nil {
		t.Fatal(err)
	}

	svc := NewService()

	// First install.
	_, err := svc.Install(Options{Workspace: tmp, InstallGit: true})
	if err != nil {
		t.Fatalf("first Install() error = %v", err)
	}

	// Second install (idempotent).
	res, err := svc.Install(Options{Workspace: tmp, InstallGit: true})
	if err != nil {
		t.Fatalf("second Install() error = %v", err)
	}
	if !res.GitHooksInstalled {
		t.Error("GitHooksInstalled = false on second run")
	}
}

// TestInstallGitHooks_TripleInstallNoDuplication verifies that running
// Install three times does not duplicate the shebang or header lines.
func TestInstallGitHooks_TripleInstallNoDuplication(t *testing.T) {
	tmp := t.TempDir()
	hooksDir := filepath.Join(tmp, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0755); err != nil {
		t.Fatal(err)
	}

	svc := NewService()

	// Install three times.
	for i := 1; i <= 3; i++ {
		if _, err := svc.Install(Options{Workspace: tmp, InstallGit: true}); err != nil {
			t.Fatalf("Install() #%d error = %v", i, err)
		}
	}

	// The pre-push hook should have exactly one shebang line.
	prePush, err := os.ReadFile(filepath.Join(hooksDir, "pre-push"))
	if err != nil {
		t.Fatal(err)
	}
	content := string(prePush)
	shebangCount := strings.Count(content, "#!/usr/bin/env bash")
	if shebangCount != 1 {
		t.Errorf("pre-push has %d shebang lines after 3 installs, want 1", shebangCount)
	}
	beginCount := strings.Count(content, hookBegin)
	if beginCount != 1 {
		t.Errorf("pre-push has %d BEGIN markers after 3 installs, want 1", beginCount)
	}

	// Same for commit-msg.
	commitMsg, err := os.ReadFile(filepath.Join(hooksDir, "commit-msg"))
	if err != nil {
		t.Fatal(err)
	}
	content = string(commitMsg)
	shebangCount = strings.Count(content, "#!/usr/bin/env bash")
	if shebangCount != 1 {
		t.Errorf("commit-msg has %d shebang lines after 3 installs, want 1", shebangCount)
	}
}

// TestInstallAgentHooks verifies that .agents/hooks.json and .codex/hooks.json
// are created with correct content.
func TestInstallAgentHooks(t *testing.T) {
	tmp := t.TempDir()

	svc := NewService()
	res, err := svc.Install(Options{
		Workspace:     tmp,
		InstallAgents: true,
	})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if !res.AgentHooksInstalled {
		t.Error("AgentHooksInstalled = false, want true")
	}

	// Check .agents/hooks.json.
	agentPath := filepath.Join(tmp, ".agents", "hooks.json")
	content, err := os.ReadFile(agentPath)
	if err != nil {
		t.Fatalf("read .agents/hooks.json: %v", err)
	}
	if !strings.Contains(string(content), "PreToolUse") {
		t.Error(".agents/hooks.json missing PreToolUse")
	}
	if !strings.Contains(string(content), "PostToolUse") {
		t.Error(".agents/hooks.json missing PostToolUse")
	}
	if !strings.Contains(string(content), "gofmt") {
		t.Error(".agents/hooks.json missing gofmt")
	}
	if !strings.Contains(string(content), "rm -rf") {
		t.Error(".agents/hooks.json missing dangerous pattern guard")
	}

	// Check .codex/hooks.json.
	codexPath := filepath.Join(tmp, ".codex", "hooks.json")
	content, err = os.ReadFile(codexPath)
	if err != nil {
		t.Fatalf("read .codex/hooks.json: %v", err)
	}
	if !strings.Contains(string(content), "PreToolUse") {
		t.Error(".codex/hooks.json missing PreToolUse")
	}
	if !strings.Contains(string(content), "gofmt") {
		t.Error(".codex/hooks.json missing gofmt")
	}
}

// TestInstall_AllHooks verifies that both Git and agent hooks can be
// installed in a single call.
func TestInstall_AllHooks(t *testing.T) {
	tmp := t.TempDir()
	hooksDir := filepath.Join(tmp, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0755); err != nil {
		t.Fatal(err)
	}

	svc := NewService()
	res, err := svc.Install(Options{
		Workspace:     tmp,
		InstallGit:    true,
		InstallAgents: true,
	})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if !res.GitHooksInstalled {
		t.Error("GitHooksInstalled = false, want true")
	}
	if !res.AgentHooksInstalled {
		t.Error("AgentHooksInstalled = false, want true")
	}
}

// TestReplaceHookSection verifies the marker-based replacement logic.
func TestReplaceHookSection(t *testing.T) {
	existing := "# Custom header\n# BEGIN PANDORX HOOK\nold content\n# END PANDORX HOOK\n# Custom footer"
	newContent := "# BEGIN PANDORX HOOK\nnew content\n# END PANDORX HOOK"

	result := replaceHookSection(existing, newContent)
	if !strings.Contains(result, "# Custom header") {
		t.Error("replacement lost custom header")
	}
	if !strings.Contains(result, "# Custom footer") {
		t.Error("replacement lost custom footer")
	}
	if !strings.Contains(result, "new content") {
		t.Error("replacement did not insert new content")
	}
	if strings.Contains(result, "old content") {
		t.Error("replacement did not remove old content")
	}
}

// TestReplaceHookSection_NoMarkers verifies that when no markers exist,
// the new content is returned as-is.
func TestReplaceHookSection_NoMarkers(t *testing.T) {
	existing := "# Some other hook content"
	newContent := "# BEGIN PANDORX HOOK\nnew\n# END PANDORX HOOK"

	result := replaceHookSection(existing, newContent)
	if result != newContent {
		t.Errorf("replaceHookSection() = %q, want %q", result, newContent)
	}
}
