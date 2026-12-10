package delegation

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestResolveWorkspacePrecedence covers S1: the flag wins over the
// environment, and the environment wins over the working directory.
func TestResolveWorkspacePrecedence(t *testing.T) {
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
		wantSource WorkspaceSource
	}{
		{
			name:       "the flag wins over the environment and the working directory",
			flagValue:  flagDir,
			envValue:   envDir,
			cwd:        cwdDir,
			wantDir:    flagDir,
			wantSource: WorkspaceSourceFlag,
		},
		{
			name:       "the environment wins over the working directory",
			flagValue:  "",
			envValue:   envDir,
			cwd:        cwdDir,
			wantDir:    envDir,
			wantSource: WorkspaceSourceEnv,
		},
		{
			name:       "the working directory is the last resort",
			flagValue:  "",
			envValue:   "",
			cwd:        cwdDir,
			wantDir:    cwdDir,
			wantSource: WorkspaceSourceCwd,
		},
		{
			name:       "an empty flag lets the environment speak",
			flagValue:  "   ",
			envValue:   envDir,
			cwd:        cwdDir,
			wantDir:    envDir,
			wantSource: WorkspaceSourceEnv,
		},
		{
			name:       "an empty environment lets the working directory speak",
			flagValue:  "",
			envValue:   "  ",
			cwd:        cwdDir,
			wantDir:    cwdDir,
			wantSource: WorkspaceSourceCwd,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveWorkspace(tc.flagValue, tc.envValue, tc.cwd)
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

// TestResolveWorkspaceResolvesTheDirectory covers S1: the declared directory
// becomes an absolute path with the symlinks evaluated.
func TestResolveWorkspaceResolvesTheDirectory(t *testing.T) {
	root := t.TempDir()
	if realRoot, err := filepath.EvalSymlinks(root); err == nil {
		root = realRoot
	}
	real := filepath.Join(root, "real")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("the machine does not allow symlinks: %v", err)
	}

	cases := []struct {
		name     string
		declared string
		chdir    string
		want     string
	}{
		{name: "a symlink is evaluated", declared: link, want: real},
		{name: "a relative path becomes absolute", declared: "real", chdir: root, want: real},
		{name: "an absolute path stays the same", declared: real, want: real},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.chdir != "" {
				t.Chdir(tc.chdir)
			}
			got, err := resolveWorkspace(tc.declared, "", tc.want)
			if err != nil {
				t.Fatalf("resolveWorkspace failed: %v", err)
			}
			if got.Dir != tc.want {
				t.Errorf("dir = %q, want %q", got.Dir, tc.want)
			}
			if !filepath.IsAbs(got.Dir) {
				t.Errorf("dir = %q, want an absolute path", got.Dir)
			}
		})
	}
}

// TestResolveWorkspaceRefusesAnInvalidDirectory covers S1: a declared
// directory that is not there is an error, not a silent fall back to the
// working directory.
func TestResolveWorkspaceRefusesAnInvalidDirectory(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "missing")
	file := filepath.Join(root, "a-file")
	if err := os.WriteFile(file, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	cwd := filepath.Join(root, "cwd")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name     string
		declared string
	}{
		{name: "a directory that does not exist", declared: missing},
		{name: "a file that is not a directory", declared: file},
		{name: "the system root", declared: string(filepath.Separator)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveWorkspace(tc.declared, "", cwd)
			if err == nil {
				t.Fatalf("resolveWorkspace accepted %q: %+v", tc.declared, got)
			}
			if !strings.Contains(err.Error(), "workspace:") {
				t.Errorf("the error does not name the workspace: %v", err)
			}
			// The error never falls back to another layer: it names the
			// directory that was declared.
			if !strings.Contains(err.Error(), tc.declared) &&
				!strings.Contains(err.Error(), filepath.Base(tc.declared)) {
				t.Errorf("the error does not name the declared directory %q: %v", tc.declared, err)
			}
		})
	}
}

// TestResolveWorkspaceRefusesADeclaredDirectoryThatIsNotThere covers the
// message the contract fixes: `workspace: "<path>" is not a directory`.
func TestResolveWorkspaceRefusesADeclaredDirectoryThatIsNotThere(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	_, err := resolveWorkspace(missing, "", t.TempDir())
	if err == nil {
		t.Fatal("expected an error")
	}
	want := `workspace: "` + missing + `" is not a directory`
	if err.Error() != want {
		t.Fatalf("error = %q, want %q", err.Error(), want)
	}
}

// TestResolveWorkspaceReadsTheWorkingDirectory covers S1: with nothing
// declared, the resolution falls back to the working directory of the
// process.
func TestResolveWorkspaceReadsTheWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	got, err := ResolveWorkspace("", "")
	if err != nil {
		t.Fatalf("ResolveWorkspace failed: %v", err)
	}
	if got.Source != WorkspaceSourceCwd {
		t.Errorf("source = %q, want %q", got.Source, WorkspaceSourceCwd)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Dir != resolved {
		t.Errorf("dir = %q, want %q", got.Dir, resolved)
	}
}
