package fs_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	agentsfs "github.com/yan2005dris-afk/pandorx/internal/agents/adapters/fs"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
)

func TestCommandsWriterFS_CommandTargetDir(t *testing.T) {
	writer := agentsfs.NewCommandsWriterFS()

	t.Run("resolves explicit commands directory location", func(t *testing.T) {
		locs := []agents.ResolvedLocation{
			{Path: "/test/.claude/commands", Kind: agents.LocationDirectory, Writable: true, Purpose: "personal slash commands"},
		}
		dir, ok := writer.CommandTargetDir(agents.AgentClaude, locs, "/test/.claude")
		if !ok || dir != "/test/.claude/commands" {
			t.Errorf("got (%q, %v), want (/test/.claude/commands, true)", dir, ok)
		}
	})

	t.Run("resolves via root fallback when no explicit command directory", func(t *testing.T) {
		dir, ok := writer.CommandTargetDir(agents.AgentAntigravity, nil, "/test/.gemini/antigravity-cli")
		if !ok || dir != "/test/.gemini/antigravity-cli/commands" {
			t.Errorf("got (%q, %v), want (/test/.gemini/antigravity-cli/commands, true)", dir, ok)
		}
	})

	t.Run("returns false when neither location nor root exists", func(t *testing.T) {
		dir, ok := writer.CommandTargetDir(agents.AgentID("unknown"), nil, "")
		if ok || dir != "" {
			t.Errorf("got (%q, %v), want ('', false)", dir, ok)
		}
	})
}

func TestCommandsWriterFS_FormatCommandFile(t *testing.T) {
	writer := agentsfs.NewCommandsWriterFS()
	cmd := agents.SlashCommand{
		ID:          "status",
		Name:        "pandorx:status",
		Description: "Muestra el estado del proyecto.",
		Invocation:  "pandorx status",
	}

	filename, content := writer.FormatCommandFile(agents.AgentClaude, cmd)
	if filename != "pandorx:status.md" {
		t.Errorf("filename = %q, want pandorx:status.md", filename)
	}

	strContent := string(content)
	if !strings.Contains(strContent, "name: pandorx:status") {
		t.Errorf("missing name frontmatter in %s", strContent)
	}
	if !strings.Contains(strContent, "pandorx status") {
		t.Errorf("missing invocation command in %s", strContent)
	}
}

func TestCommandsWriterFS_WriteAndRemoveCommandFile(t *testing.T) {
	writer := agentsfs.NewCommandsWriterFS()
	tempDir := t.TempDir()
	targetPath := filepath.Join(tempDir, "commands", "pandorx:status.md")
	content := []byte("---\nname: pandorx:status\n---\n")

	if err := writer.WriteCommandFile(targetPath, content); err != nil {
		t.Fatalf("WriteCommandFile: %v", err)
	}

	info, err := os.Stat(targetPath)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("file mode = %v, want 0644", info.Mode().Perm())
	}

	digest := writer.Digest(content)
	if digest == "" {
		t.Error("digest is empty")
	}

	if err := writer.RemoveCommandFile(targetPath); err != nil {
		t.Fatalf("RemoveCommandFile: %v", err)
	}

	if _, err := os.Stat(targetPath); !os.IsNotExist(err) {
		t.Errorf("file still exists after removal")
	}
}
