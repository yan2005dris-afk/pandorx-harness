package cli

import (
	"bytes"
	"context"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	govfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/mock"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// TestWorkspaceResolutionUsesFlagEnvCwdPriority covers S1: the flag wins over
// the environment, and the environment wins over the working directory. The
// resolution happens once, so every component sees the same
// workspace.
func TestWorkspaceResolutionUsesFlagEnvCwdPriority(t *testing.T) {
	root := t.TempDir()
	if realRoot, err := filepath.EvalSymlinks(root); err == nil {
		root = realRoot
	}
	flagDir := filepath.Join(root, "from-flag")
	envDir := filepath.Join(root, "from-env")
	cwdDir := filepath.Join(root, "from-cwd")
	for _, dir := range []string{flagDir, envDir, cwdDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		name       string
		flagValue  string
		envValue   string
		cwd        string
		wantDir    string
		wantSource orchdelegation.WorkspaceSource
	}{
		{
			name:       "the flag wins over the environment and the working directory",
			flagValue:  flagDir,
			envValue:   envDir,
			cwd:        cwdDir,
			wantDir:    flagDir,
			wantSource: orchdelegation.WorkspaceSourceFlag,
		},
		{
			name:       "the environment wins over the working directory",
			flagValue:  "",
			envValue:   envDir,
			cwd:        cwdDir,
			wantDir:    envDir,
			wantSource: orchdelegation.WorkspaceSourceEnv,
		},
		{
			name:       "the working directory is the last resort",
			flagValue:  "",
			envValue:   "",
			cwd:        cwdDir,
			wantDir:    cwdDir,
			wantSource: orchdelegation.WorkspaceSourceCwd,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(orchdelegation.WorkspaceEnvVar, tc.envValue)
			t.Chdir(tc.cwd)

			got, err := resolveWorkspace(tc.flagValue)
			if err != nil {
				t.Fatalf("resolveWorkspace failed: %v", err)
			}
			if got.Dir != tc.wantDir {
				t.Errorf("dir = %q, want %q", got.Dir, tc.wantDir)
			}
			if got.Source != tc.wantSource {
				t.Errorf("source = %q, want %q", got.Source, tc.wantSource)
			}
		})
	}
}

// TestWorkspaceResolutionRejectsMissingDirectory covers S1: a
// declared workspace that does not exist stops composition instead of
// degrading to the working directory.
func TestWorkspaceResolutionRejectsMissingDirectory(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	t.Setenv(orchdelegation.WorkspaceEnvVar, "")

	_, err := resolveWorkspace(missing)
	if err == nil {
		t.Fatal("the server accepted a workspace that is not there")
	}
	if !strings.Contains(err.Error(), "workspace:") {
		t.Errorf("the error does not name the workspace: %v", err)
	}
	if !strings.Contains(err.Error(), missing) {
		t.Errorf("the error does not name the declared directory: %v", err)
	}
}

// TestDatabasePathBelongsToWorkspace covers S3: the base of
// the project is the one of the resolved workspace. The explicit --db wins
// over it, and so does PANDORX_DB.
func TestDatabasePathBelongsToWorkspace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PANDORX_HOME", home)
	t.Setenv("PANDORX_DB", "")

	workspace := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workspace, ".pandorx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(workspace, ".pandorx", "config.json"),
		[]byte(`{"project_name":"my-project"}`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	want := filepath.Join(home, "projects", "my-project", "pandorx.db")

	t.Run("the database of the workspace", func(t *testing.T) {
		got, err := resolveDBPath("", workspace)
		if err != nil {
			t.Fatalf("resolveDBPath failed: %v", err)
		}
		if got != want {
			t.Errorf("db path = %q, want %q", got, want)
		}
	})

	t.Run("the environment wins over the workspace", func(t *testing.T) {
		t.Setenv("PANDORX_DB", filepath.Join(home, "from-env.db"))
		got, err := resolveDBPath("", workspace)
		if err != nil {
			t.Fatalf("resolveDBPath failed: %v", err)
		}
		if got != filepath.Join(home, "from-env.db") {
			t.Errorf("db path = %q, want the one of the environment", got)
		}
	})

	t.Run("the flag wins over the environment and the workspace", func(t *testing.T) {
		explicit := filepath.Join(home, "from-flag.db")
		got, err := resolveDBPath(explicit, workspace)
		if err != nil {
			t.Fatalf("resolveDBPath failed: %v", err)
		}
		if got != explicit {
			t.Errorf("db path = %q, want %q", got, explicit)
		}
	})
}

// TestDelegationPolicyFollowsWorkspace covers S3: the policy of the
// project is read from the resolved workspace, and not from the working
// directory of the process.
func TestDelegationPolicyFollowsWorkspace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	workspace := t.TempDir()
	elsewhere := t.TempDir()
	t.Chdir(elsewhere)

	// The machine trusts the delegation...
	writeDelegationPolicy(t, filepath.Join(home, ".pandorx"), governance.DelegationPolicy{
		Allowed: true,
		Reason:  "the machine trusts it",
	})
	// ... the working directory refuses the delegation...
	writeDelegationPolicy(t, filepath.Join(elsewhere, ".pandorx"), governance.DelegationPolicy{
		Allowed: false,
		Reason:  "refused here",
	})
	// ... and the workspace allows it.
	writeDelegationPolicy(t, filepath.Join(workspace, ".pandorx"), governance.DelegationPolicy{
		Allowed: true,
		Reason:  "trusted here",
	})

	cmd := &cobra.Command{}
	var errBuf bytes.Buffer
	cmd.SetErr(&errBuf)

	cfg, _, closeFn, err := BuildDelegationConfig(cmd, DelegationOptions{
		DBPath:       filepath.Join(workspace, ".pandorx", "pandorx.db"),
		WorkspaceDir: workspace,
		Workspace:    &orchdelegation.Workspace{Dir: workspace, Source: orchdelegation.WorkspaceSourceFlag},
		Providers:    []run_flow.Provider{mock.New()},
		WarnPrefix:   "pandorx delegate",
	})
	if err != nil {
		t.Fatalf("BuildDelegationConfig failed: %v", err)
	}
	defer closeFn()

	if cfg.WorkspaceDir != workspace {
		t.Errorf("workspace dir = %q, want %q", cfg.WorkspaceDir, workspace)
	}

	allowed, err := cfg.Authorization.DelegationAllowed(context.Background())
	if err != nil {
		t.Fatalf("the authorization could not be read: %v", err)
	}
	if !allowed {
		t.Fatal("the policy of the workspace was not read: the working directory decided")
	}
}

// TestDelegationCompositionUsesResolvedWorkspace covers S3: the
// composition takes the workspace from the resolution, not from a second
// source that could disagree with it.
func TestDelegationCompositionUsesResolvedWorkspace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	workspace := t.TempDir()
	cmd := &cobra.Command{}
	cmd.SetErr(&bytes.Buffer{})

	cfg, _, closeFn, err := BuildDelegationConfig(cmd, DelegationOptions{
		DBPath:       filepath.Join(workspace, ".pandorx", "pandorx.db"),
		WorkspaceDir: ".",
		Workspace:    &orchdelegation.Workspace{Dir: workspace, Source: orchdelegation.WorkspaceSourceEnv},
		Providers:    []run_flow.Provider{mock.New()},
		WarnPrefix:   "pandorx delegate",
	})
	if err != nil {
		t.Fatalf("BuildDelegationConfig failed: %v", err)
	}
	defer closeFn()

	if cfg.WorkspaceDir != workspace {
		t.Errorf("workspace dir = %q, want the resolved one %q", cfg.WorkspaceDir, workspace)
	}
	if cfg.Workspace == nil {
		t.Fatal("the configuration does not carry the resolution of the workspace")
	}
	if cfg.Workspace.Dir != workspace || cfg.Workspace.Source != orchdelegation.WorkspaceSourceEnv {
		t.Errorf("workspace = %+v, want %q from %q", cfg.Workspace, workspace, orchdelegation.WorkspaceSourceEnv)
	}
	if cfg.DBPath != filepath.Join(workspace, ".pandorx", "pandorx.db") {
		t.Errorf("db path = %q, want the one of the workspace", cfg.DBPath)
	}
}

// TestDelegationConfigErrorNamesWorkspace covers S6: the error
// says which workspace was tried and where its base is, instead of being a
// generic failure.
func TestDelegationConfigErrorNamesWorkspace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	workspace := t.TempDir()
	// A file where the directory of the base should be: the base cannot be
	// created there.
	blocker := filepath.Join(workspace, "blocker")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(blocker, "pandorx.db")

	cmd := &cobra.Command{}
	cmd.SetErr(&bytes.Buffer{})

	_, _, _, err := BuildDelegationConfig(cmd, DelegationOptions{
		DBPath:       dbPath,
		WorkspaceDir: workspace,
		Workspace:    &orchdelegation.Workspace{Dir: workspace, Source: orchdelegation.WorkspaceSourceFlag},
		Providers:    []run_flow.Provider{mock.New()},
		WarnPrefix:   "pandorx delegate",
	})
	if err == nil {
		t.Fatal("the composition accepted a base that does not open")
	}
	if !strings.Contains(err.Error(), workspace) {
		t.Errorf("the error does not name the workspace: %v", err)
	}
	if !strings.Contains(err.Error(), dbPath) {
		t.Errorf("the error does not name the base: %v", err)
	}
}

// writeDelegationPolicy writes the policy of a project in the directory that
// holds it.
func writeDelegationPolicy(t *testing.T, dir string, policy governance.DelegationPolicy) {
	t.Helper()
	store := govfs.NewDelegationPolicyStoreFS(filepath.Join(dir, govfs.DelegationPolicyFileName))
	if err := store.Save(policy); err != nil {
		t.Fatalf("save the policy in %s: %v", dir, err)
	}
}
