package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodexTOMLMCPWriter_EnsureSandboxWritableRoot(t *testing.T) {
	t.Run("appends section when absent and is idempotent", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.toml")
		initial := "model = \"gpt-5.5\"\n"
		if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
			t.Fatal(err)
		}

		w := &CodexTOMLMCPWriter{}
		changed, err := w.EnsureSandboxWritableRoot(path, "/home/dev/.pandorx")
		if err != nil || !changed {
			t.Fatalf("first EnsureSandboxWritableRoot = (%v, %v), want (true, nil)", changed, err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(got)
		if !strings.Contains(text, "model = \"gpt-5.5\"") ||
			!strings.Contains(text, "[sandbox_workspace_write]") ||
			!strings.Contains(text, `writable_roots = ["/home/dev/.pandorx"]`) {
			t.Fatalf("unexpected config.toml:\n%s", text)
		}

		changed, err = w.EnsureSandboxWritableRoot(path, "/home/dev/.pandorx")
		if err != nil || changed {
			t.Fatalf("second EnsureSandboxWritableRoot = (%v, %v), want (false, nil)", changed, err)
		}
	})

	t.Run("preserves existing writable_roots and other keys", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.toml")
		initial := "[sandbox_workspace_write]\nnetwork_access = false\nwritable_roots = [\n  \"/opt/cache\",\n]\n\n[mcp_servers.demo]\ncommand = \"demo\"\n"
		if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
			t.Fatal(err)
		}

		w := &CodexTOMLMCPWriter{}
		changed, err := w.EnsureSandboxWritableRoot(path, "/home/dev/.pandorx")
		if err != nil || !changed {
			t.Fatalf("EnsureSandboxWritableRoot = (%v, %v), want (true, nil)", changed, err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(got)
		if !strings.Contains(text, "network_access = false") ||
			!strings.Contains(text, `writable_roots = ["/opt/cache", "/home/dev/.pandorx"]`) ||
			!strings.Contains(text, "[mcp_servers.demo]") {
			t.Fatalf("unexpected config.toml:\n%s", text)
		}
	})
}
