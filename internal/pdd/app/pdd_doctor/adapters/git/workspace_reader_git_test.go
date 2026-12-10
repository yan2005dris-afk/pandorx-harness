package git

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	// Scrub GIT_* environment variables so that git invocations in temp
	// repos do not inherit the hook context (GIT_DIR, GIT_WORK_TREE, etc.)
	// and accidentally operate on the parent repo.
	cmd.Env = scrubGitEnv(os.Environ())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func scrubGitEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		key := e[:strings.IndexByte(e, '=')]
		if !strings.HasPrefix(key, "GIT_") {
			out = append(out, e)
		}
	}
	return out
}

// newRepo builds a temp repository with a committed duplicate item
// (pdd/active/dup.md and pdd/archive/dup.md) on a develop branch.
func newRepo(t *testing.T) string {
	t.Helper()
	clearGitEnvForTest(t)
	root := t.TempDir()
	gitIn(t, root, "init", "-q", "-b", "develop")
	gitIn(t, root, "config", "user.name", "Test")
	gitIn(t, root, "config", "user.email", "test@example.com")
	for _, rel := range []string{"pdd/active/dup.md", "pdd/archive/dup.md"} {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("# dup\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-q", "-m", "seed dup item")
	return root
}

// clearGitEnvForTest unsets GIT_* environment variables for the current test
// process so that production code paths do not inherit a hook context.
func clearGitEnvForTest(t *testing.T) {
	t.Helper()
	var keys []string
	for _, e := range os.Environ() {
		key := e[:strings.IndexByte(e, '=')]
		if strings.HasPrefix(key, "GIT_") {
			keys = append(keys, key)
		}
	}
	for _, key := range keys {
		_ = os.Unsetenv(key)
	}
}

func TestWorkspaceReaderGit_MutationsStayInRoot(t *testing.T) {
	// The test process runs inside this package directory, which belongs to a
	// different repository than the temp root. Mutations must hit the root only.
	root := newRepo(t)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(cwd, root) {
		t.Fatalf("cwd %q must be outside root %q for this test to mean anything", cwd, root)
	}

	r := NewWorkspaceReaderGit(root)

	if err := r.Remove("pdd/active/dup.md"); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "pdd/active/dup.md")); !os.IsNotExist(err) {
		t.Fatalf("active copy must be gone from root, stat err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "pdd/archive/dup.md")); err != nil {
		t.Fatalf("archive copy must remain in root: %v", err)
	}

	items, err := r.ListActiveItems()
	if err != nil {
		t.Fatalf("ListActiveItems() error = %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("ListActiveItems() = %v, want none", items)
	}
}

func TestWorkspaceReaderGit_RunGitUsesDashC(t *testing.T) {
	root := newRepo(t)
	r := NewWorkspaceReaderGit(root)

	// rev-parse --show-toplevel reports the repository git actually operated on.
	out, err := r.runGit("rev-parse", "--show-toplevel")
	if err != nil {
		t.Fatalf("runGit() error = %v", err)
	}
	want, _ := filepath.EvalSymlinks(root)
	got, _ := filepath.EvalSymlinks(strings.TrimSpace(string(out)))
	if got != want {
		t.Fatalf("git operated on %q, want root %q", got, want)
	}
}

func TestWorkspaceReaderGit_ReadFileRefusesOversizedFiles(t *testing.T) {
	root := newRepo(t)
	big := filepath.Join(root, "pdd/active/big.md")
	if err := os.WriteFile(big, make([]byte, MaxFileBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	r := NewWorkspaceReaderGit(root)

	_, err := r.ReadFile("pdd/active/big.md")
	if !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("ReadFile() error = %v, want ErrFileTooLarge", err)
	}

	if _, err := r.ReadFile("pdd/active/dup.md"); err != nil {
		t.Fatalf("small file must still be readable: %v", err)
	}
}

func TestWorkspaceReaderGit_MergedBranchesAndSlug(t *testing.T) {
	root := newRepo(t)
	gitIn(t, root, "checkout", "-q", "-b", "feat-x")
	gitIn(t, root, "commit", "-q", "--allow-empty", "-m", "feat: x")
	gitIn(t, root, "checkout", "-q", "develop")
	gitIn(t, root, "merge", "-q", "--no-ff", "feat-x", "-m", "merge feat-x")

	r := NewWorkspaceReaderGit(root)
	branches, err := r.MergedBranches()
	if err != nil {
		t.Fatalf("MergedBranches() error = %v", err)
	}
	found := false
	for _, b := range branches {
		if b == "feat-x" {
			found = true
		}
	}
	if !found {
		t.Fatalf("MergedBranches() = %v, want feat-x", branches)
	}

	ok, err := r.SlugInDevelopCommits("seed dup item")
	if err != nil || !ok {
		t.Fatalf("SlugInDevelopCommits() = %v, %v; want true, nil", ok, err)
	}
}
