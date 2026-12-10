package sqlite

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func TestGlobalCatalogPath(t *testing.T) {
	t.Run("lives under the pandorx directory of the home", func(t *testing.T) {
		got, err := GlobalCatalogPath("/home/tester")
		if err != nil {
			t.Fatalf("path: %v", err)
		}
		want := filepath.Join("/home/tester", ".pandorx", "capabilities.db")
		if got != want {
			t.Fatalf("path = %q, want %q", got, want)
		}
	})

	t.Run("resolves the user home when the home is empty", func(t *testing.T) {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Skipf("no home directory: %v", err)
		}
		got, err := GlobalCatalogPath("")
		if err != nil {
			t.Fatalf("path: %v", err)
		}
		want := filepath.Join(home, ".pandorx", "capabilities.db")
		if got != want {
			t.Fatalf("path = %q, want %q", got, want)
		}
	})
}

func TestOpenGlobalCatalog(t *testing.T) {
	t.Run("creates the file and the capabilities table", func(t *testing.T) {
		home := t.TempDir()
		sink, err := OpenGlobalCatalog(home)
		if err != nil {
			t.Fatalf("open global catalog: %v", err)
		}
		defer sink.Close()

		path, err := GlobalCatalogPath(home)
		if err != nil {
			t.Fatalf("path: %v", err)
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
	})

	t.Run("does not touch the workspace catalog", func(t *testing.T) {
		home := t.TempDir()
		workspace := filepath.Join(home, "workspace", ".pandorx", "pandorx.db")

		sink, err := OpenGlobalCatalog(home)
		if err != nil {
			t.Fatalf("open global catalog: %v", err)
		}
		defer sink.Close()

		if _, err := os.Stat(workspace); !os.IsNotExist(err) {
			t.Fatalf("the global catalog created %s", workspace)
		}
	})
}

func TestGlobalCatalogHoldsCapabilities(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()

	sink, err := OpenGlobalCatalog(home)
	if err != nil {
		t.Fatalf("open global catalog: %v", err)
	}
	defer sink.Close()

	profile := governance.AgentProfile{
		ID:       "implementer",
		Version:  "1.0.0",
		Provider: "antigravity",
		Model:    "gemini-2.5-flash",
	}
	if err := sink.RegisterAgentProfile(ctx, profile); err != nil {
		t.Fatalf("register profile: %v", err)
	}

	got, err := sink.GetAgentProfile(ctx, "implementer")
	if err != nil {
		t.Fatalf("get profile: %v", err)
	}
	if got.Provider != "antigravity" || got.Model != "gemini-2.5-flash" {
		t.Fatalf("profile = %+v, want provider antigravity and model gemini-2.5-flash", got)
	}

	profiles, err := sink.ListAgentProfiles(ctx)
	if err != nil {
		t.Fatalf("list profiles: %v", err)
	}
	if len(profiles) != 1 || profiles[0].ID != "implementer" {
		t.Fatalf("profiles = %+v, want exactly implementer", profiles)
	}
}

func TestGlobalCatalogIsSeparateFromTheWorkspaceCatalog(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	workspacePath := filepath.Join(t.TempDir(), "pandorx.db")

	global, err := OpenGlobalCatalog(home)
	if err != nil {
		t.Fatalf("open global catalog: %v", err)
	}
	defer global.Close()

	workspace, err := Open(workspacePath)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	defer workspace.Close()

	profile := governance.AgentProfile{ID: "implementer", Version: "1.0.0"}
	if err := global.RegisterAgentProfile(ctx, profile); err != nil {
		t.Fatalf("register in the global catalog: %v", err)
	}

	if _, err := workspace.GetAgentProfile(ctx, "implementer"); err == nil {
		t.Fatal("the workspace catalog sees the global profile")
	}
	if _, err := global.GetAgentProfile(ctx, "implementer"); err != nil {
		t.Fatalf("the global catalog lost its own profile: %v", err)
	}
}
