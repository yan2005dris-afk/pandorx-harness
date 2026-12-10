package host_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/agents/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/agents/adapters/host"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/testfake"
)

func TestEnvironmentLookPath(t *testing.T) {
	env := host.NewEnvironmentHost()

	t.Run("resolves a real binary", func(t *testing.T) {
		path, err := env.LookPath("sh")
		if err != nil {
			t.Fatalf("LookPath(sh): %v", err)
		}
		if path == "" {
			t.Error("expected a resolved path")
		}
	})

	t.Run("unknown binary is an error", func(t *testing.T) {
		if _, err := env.LookPath("pandorx-definitely-not-a-real-binary"); err == nil {
			t.Fatal("expected an error for an unknown binary")
		}
	})
}

func TestEnvironmentPathExistsAndIsDir(t *testing.T) {
	env := host.NewEnvironmentHost()
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	t.Run("existing file", func(t *testing.T) {
		exists, err := env.PathExists(file)
		if err != nil || !exists {
			t.Errorf("PathExists = %v, %v; want true, nil", exists, err)
		}
		isDir, err := env.IsDir(file)
		if err != nil || isDir {
			t.Errorf("IsDir = %v, %v; want false, nil", isDir, err)
		}
	})

	t.Run("existing directory", func(t *testing.T) {
		exists, err := env.PathExists(dir)
		if err != nil || !exists {
			t.Errorf("PathExists = %v, %v; want true, nil", exists, err)
		}
		isDir, err := env.IsDir(dir)
		if err != nil || !isDir {
			t.Errorf("IsDir = %v, %v; want true, nil", isDir, err)
		}
	})

	t.Run("missing path", func(t *testing.T) {
		exists, err := env.PathExists(filepath.Join(dir, "nope"))
		if err != nil || exists {
			t.Errorf("PathExists = %v, %v; want false, nil", exists, err)
		}
	})
}

func TestEnvironmentFileVersion(t *testing.T) {
	env := host.NewEnvironmentHost()
	dir := t.TempDir()

	t.Run("returns the first line of the version output", func(t *testing.T) {
		script := testfake.Install(t, dir, "agent", testfake.Spec{
			Stdout: "2.4.1 (Fake Agent)\nsecond line\n",
		})

		got, err := env.FileVersion(context.Background(), script)
		if err != nil {
			t.Fatalf("FileVersion: %v", err)
		}
		if got != "2.4.1 (Fake Agent)" {
			t.Errorf("version = %q", got)
		}
	})

	t.Run("empty output is an error", func(t *testing.T) {
		script := testfake.Install(t, dir, "silent", testfake.Spec{})

		if _, err := env.FileVersion(context.Background(), script); err == nil {
			t.Fatal("expected an error for empty version output")
		}
	})

	t.Run("failing command is an error", func(t *testing.T) {
		script := testfake.Install(t, dir, "broken", testfake.Spec{ExitCode: 3})

		if _, err := env.FileVersion(context.Background(), script); err == nil {
			t.Fatal("expected an error for a failing version command")
		}
	})
}

func TestManifestManagedAgents(t *testing.T) {
	t.Run("missing manifest means nothing is managed", func(t *testing.T) {
		m := &fs.ManifestStoreFS{HomeDir: t.TempDir()}
		got, err := m.ManagedAgents(context.Background())
		if err != nil {
			t.Fatalf("ManagedAgents: %v", err)
		}
		if len(got) != 0 {
			t.Errorf("expected no managed agents, got %v", got)
		}
	})

	t.Run("managed agents are read from the manifest", func(t *testing.T) {
		home := t.TempDir()
		dir := filepath.Join(home, ".pandorx", "agents")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		payload := `{"agents":{"claude":true,"codex":false,"mcode":true}}`
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(payload), 0o600); err != nil {
			t.Fatalf("write manifest: %v", err)
		}

		m := &fs.ManifestStoreFS{HomeDir: home}
		got, err := m.ManagedAgents(context.Background())
		if err != nil {
			t.Fatalf("ManagedAgents: %v", err)
		}
		if !got[agents.AgentClaude] {
			t.Error("expected claude to be managed")
		}
		if got[agents.AgentCodex] {
			t.Error("expected codex to not be managed")
		}
		if !got[agents.AgentMCode] {
			t.Error("expected mcode to be managed")
		}
	})

	t.Run("a manifest naming an agent the registry no longer knows is tolerated", func(t *testing.T) {
		home := t.TempDir()
		dir := filepath.Join(home, ".pandorx", "agents")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		// A manifest written before the registry narrowed still names the
		// agents it managed. Reading it must not fail, and the entries it
		// holds for agents pandorx no longer registers must survive the
		// read, so narrowing the registry cannot silently drop a record of
		// what was applied.
		payload := `{"agents":{"claude":true,"opencode":true,"pi":false}}`
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(payload), 0o600); err != nil {
			t.Fatalf("write manifest: %v", err)
		}

		m := &fs.ManifestStoreFS{HomeDir: home}
		got, err := m.ManagedAgents(context.Background())
		if err != nil {
			t.Fatalf("ManagedAgents on a manifest written before the narrowing: %v", err)
		}
		if !got[agents.AgentClaude] {
			t.Error("expected claude to still be managed")
		}
		if !got["opencode"] {
			t.Error("expected the entry of an agent the registry no longer knows to survive the read")
		}
	})

	t.Run("malformed manifest is an error", func(t *testing.T) {
		home := t.TempDir()
		dir := filepath.Join(home, ".pandorx", "agents")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte("{not json"), 0o600); err != nil {
			t.Fatalf("write manifest: %v", err)
		}

		m := &fs.ManifestStoreFS{HomeDir: home}
		if _, err := m.ManagedAgents(context.Background()); err == nil {
			t.Fatal("expected an error for a malformed manifest")
		}
	})
}
