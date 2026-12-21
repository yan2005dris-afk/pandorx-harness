package worktree

import (
	"os"
	"path/filepath"
	"testing"
)

// terminalGCTestRepo creates a real git repository and an isolated worktree
// base under t.TempDir(), so no test touches the user's worktrees.
func terminalGCTestRepo(t *testing.T) (repo, base string, mgr *WorktreeManager) {
	t.Helper()
	runFlowClearGitEnvForTest(t)
	repo = t.TempDir()
	runGitCmd(t, repo, "init", "-q")
	runGitCmd(t, repo, "config", "user.email", "test@pandorx.local")
	runGitCmd(t, repo, "config", "user.name", "Pandorx Test")
	runGitCmd(t, repo, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGitCmd(t, repo, "add", ".")
	runGitCmd(t, repo, "commit", "-q", "-m", "init")
	base = filepath.Join(t.TempDir(), "worktrees")
	t.Setenv("PANDORX_WORKTREE_DIR", base)
	return repo, base, NewWorktreeManager(repo)
}

func terminalGCTestWorktree(t *testing.T, mgr *WorktreeManager, jobID string) *JobWorktree {
	t.Helper()
	wt, err := mgr.Create(t.Context(), jobID)
	if err != nil {
		t.Fatalf("create worktree %s: %v", jobID, err)
	}
	return wt
}

func TestWorktreeMarkerWrittenOnCreateAndReopen(t *testing.T) {
	repo, _, mgr := terminalGCTestRepo(t)
	wt := terminalGCTestWorktree(t, mgr, "job-marker")
	marker, ok := readWorktreeMarker(wt.Dir)
	if !ok || marker.JobID != "job-marker" || marker.Branch != wt.Branch || marker.RepoRoot != repo {
		t.Fatalf("marker = %+v, ok=%t; want the created job and branch", marker, ok)
	}
	gitdir, ok := worktreeGitdir(wt.Dir)
	if !ok {
		t.Fatal("no gitdir")
	}
	if err := os.Remove(filepath.Join(gitdir, worktreeMarkerName)); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.ReopenInput(t.Context(), "job-marker", wt.Dir, wt.Branch, wt.BaseSHA()); err != nil {
		t.Fatal(err)
	}
	if _, ok := readWorktreeMarker(wt.Dir); !ok {
		t.Fatal("reopen must rewrite the marker")
	}
}
