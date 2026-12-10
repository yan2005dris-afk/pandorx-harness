package apply_skills

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func TestTheApplyPublishesSlashCommands(t *testing.T) {
	home := t.TempDir()
	manifest := testManifest(
		[]agents.AgentID{agents.AgentClaude, agents.AgentAntigravity},
		nil,
		nil,
	)

	service := newTestService(t, home, nil, manifest, nil, governance.BuiltinRoles())

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}

	// 4 commands for Claude + 4 commands for Antigravity = 8
	if len(report.PublishedCommands) != 8 {
		t.Fatalf("published commands = %d, want 8 (4 per agent)", len(report.PublishedCommands))
	}

	claudeCmdDir := filepath.Join(home, ".claude", "commands")
	for _, cmd := range agents.DefaultSlashCommands() {
		cmdFile := filepath.Join(claudeCmdDir, "pandorx:"+cmd.ID+".md")
		data, err := os.ReadFile(cmdFile)
		if err != nil {
			t.Fatalf("read claude command %s: %v", cmd.ID, err)
		}
		content := string(data)
		if !strings.Contains(content, "name: "+cmd.Name) {
			t.Errorf("claude command %s missing name frontmatter: %s", cmd.ID, content)
		}
		if !strings.Contains(content, cmd.Invocation) {
			t.Errorf("claude command %s missing invocation: %s", cmd.ID, content)
		}
	}

	storedManifest, ok, err := service.manifest.Read(context.Background())
	if err != nil || !ok {
		t.Fatalf("failed to read stored manifest: %v", err)
	}
	for _, id := range []agents.AgentID{agents.AgentClaude, agents.AgentAntigravity} {
		pubAgent, exists := storedManifest.Global.Published[id]
		if !exists {
			t.Fatalf("agent %s not in published manifest", id)
		}
		if len(pubAgent.Commands) != 4 {
			t.Errorf("agent %s has %d published commands in manifest, want 4", id, len(pubAgent.Commands))
		}
	}
}

func TestTheApplyCommandsIsIdempotent(t *testing.T) {
	home := t.TempDir()
	manifest := testManifest(
		[]agents.AgentID{agents.AgentClaude},
		nil,
		nil,
	)

	service := newTestService(t, home, nil, manifest, nil, governance.BuiltinRoles())

	report1, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("first apply failed: %v", err)
	}
	for _, p := range report1.PublishedCommands {
		if p.Action != ActionWritten {
			t.Errorf("first run action = %s, want %s", p.Action, ActionWritten)
		}
	}

	report2, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("second apply failed: %v", err)
	}
	for _, p := range report2.PublishedCommands {
		if p.Action != ActionUnchanged {
			t.Errorf("second run action = %s, want %s", p.Action, ActionUnchanged)
		}
	}
}

func TestTheApplyCommandsIsReversible(t *testing.T) {
	home := t.TempDir()
	manifest := testManifest(
		[]agents.AgentID{agents.AgentClaude},
		nil,
		nil,
	)

	service := newTestService(t, home, nil, manifest, nil, governance.BuiltinRoles())

	_, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}

	claudeFile := filepath.Join(home, ".claude", "commands", "pandorx:status.md")
	if _, err := os.Stat(claudeFile); err != nil {
		t.Fatalf("claude command file not created before revert: %v", err)
	}

	revertReport, err := service.Revert(context.Background(), Request{})
	if err != nil {
		t.Fatalf("revert failed: %v", err)
	}

	if _, err := os.Stat(claudeFile); !os.IsNotExist(err) {
		t.Errorf("claude command file still exists after revert: %v", err)
	}

	cmdRemovals := 0
	for _, rem := range revertReport.Removed {
		if rem.Command != "" {
			cmdRemovals++
		}
	}
	if cmdRemovals != 4 {
		t.Errorf("removed %d commands, want 4", cmdRemovals)
	}
}

func TestTheApplyCommandsDoesNotOverwriteExternalFiles(t *testing.T) {
	home := t.TempDir()
	manifest := testManifest(
		[]agents.AgentID{agents.AgentClaude},
		nil,
		nil,
	)

	// Pre-create external file not managed by pandorx
	claudeCmdDir := filepath.Join(home, ".claude", "commands")
	if err := os.MkdirAll(claudeCmdDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	targetFile := filepath.Join(claudeCmdDir, "pandorx:status.md")
	userContent := "user custom command"
	if err := os.WriteFile(targetFile, []byte(userContent), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	service := newTestService(t, home, nil, manifest, nil, governance.BuiltinRoles())

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}

	foundSkipped := false
	for _, sk := range report.Skipped {
		if strings.Contains(sk.Reason, "already exists and is not pandorx's") {
			foundSkipped = true
			break
		}
	}
	if !foundSkipped {
		t.Errorf("expected skip for pre-existing unmanaged file, got skips: %+v", report.Skipped)
	}

	// Verify file content was preserved
	readBack, err := os.ReadFile(targetFile)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(readBack) != userContent {
		t.Errorf("user file was overwritten: %q", string(readBack))
	}
}
