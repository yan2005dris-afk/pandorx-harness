package run_flow

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDefaultWorktreeBaseDirLeavesTmp(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PANDORX_WORKTREE_DIR", "")
	t.Setenv("PANDORX_HOME", home)
	if got, want := defaultWorktreeBaseDir(), filepath.Join(home, "worktrees"); got != want {
		t.Fatalf("base dir = %q, want %q", got, want)
	}
	t.Setenv("PANDORX_WORKTREE_DIR", "/explicit")
	if got := defaultWorktreeBaseDir(); got != "/explicit" {
		t.Fatalf("explicit dir = %q", got)
	}
}

func TestCollectOrphanWorktreesKeepsLiveOnes(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	base := t.TempDir()
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	newRepo := func() string {
		repo := t.TempDir()
		git(repo, "init", "-q")
		git(repo, "commit", "-q", "--allow-empty", "-m", "init")
		return repo
	}
	liveRepo, deadRepo := newRepo(), newRepo()
	live, orphan := filepath.Join(base, "live"), filepath.Join(base, "orphan")
	git(liveRepo, "worktree", "add", "-q", live)
	git(deadRepo, "worktree", "add", "-q", orphan)
	if err := os.RemoveAll(deadRepo); err != nil { // the source repository disappears
		t.Fatal(err)
	}
	plain := filepath.Join(base, "not-a-worktree")
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatal(err)
	}

	dry, err := CollectOrphanWorktrees(base, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(dry) != 1 || dry[0] != orphan {
		t.Fatalf("dry run = %v, want only the orphan", dry)
	}
	if _, err := os.Stat(orphan); err != nil {
		t.Fatal("dry run must not delete")
	}

	removed, err := CollectOrphanWorktrees(base, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 {
		t.Fatalf("removed = %v", removed)
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatal("orphan still present")
	}
	for _, keep := range []string{live, plain} {
		if _, err := os.Stat(keep); err != nil {
			t.Fatalf("%s must be kept: %v", keep, err)
		}
	}
	if got, _ := CollectOrphanWorktrees(filepath.Join(base, "missing"), false); len(got) != 0 {
		t.Fatal("a missing base dir is not an error and removes nothing")
	}
}
