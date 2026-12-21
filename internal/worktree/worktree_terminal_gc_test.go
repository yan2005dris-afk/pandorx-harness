package worktree

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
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

func terminalGCLookup(snapshots map[string]JobSnapshot) JobLookup {
	return func(_ context.Context, id string) (JobSnapshot, bool, error) {
		snapshot, ok := snapshots[id]
		return snapshot, ok, nil
	}
}

func terminalGCItemFor(t *testing.T, report TerminalGCReport, dir string) TerminalGCItem {
	t.Helper()
	for _, item := range report.Items {
		if item.Dir == dir {
			return item
		}
	}
	t.Fatalf("no report item for %s: %+v", dir, report.Items)
	return TerminalGCItem{}
}

func TestCollectTerminalWorktreesEligibility(t *testing.T) {
	repo, base, mgr := terminalGCTestRepo(t)
	now := time.Now().UTC()
	old := now.Add(-48 * time.Hour)
	dirs := map[string]string{}
	for _, id := range []string{"job-old", "job-recent", "job-running", "job-zero", "job-leased", "job-unknown"} {
		dirs[id] = terminalGCTestWorktree(t, mgr, id).Dir
	}
	jobs := terminalGCLookup(map[string]JobSnapshot{
		"job-old":     {ID: "job-old", State: "failed", Terminal: true, FinishedAt: old},
		"job-recent":  {ID: "job-recent", State: "failed", Terminal: true, FinishedAt: now.Add(-time.Hour)},
		"job-running": {ID: "job-running", State: "running", Terminal: false, FinishedAt: old},
		"job-zero":    {ID: "job-zero", State: "failed", Terminal: true},
		"job-leased":  {ID: "job-leased", State: "failed", Terminal: true, FinishedAt: old, LeaseAlive: true},
	})

	report, err := CollectTerminalWorktrees(t.Context(), TerminalGCOptions{
		BaseDir: base, RepoRoot: repo, OlderThan: 24 * time.Hour, DryRun: true, Now: now, Jobs: jobs,
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		job    string
		reason string
	}{
		{"job-old", ""},
		{"job-recent", reasonTooRecent},
		{"job-running", reasonJobNotTerminal},
		{"job-zero", reasonNoFinishedAt},
		{"job-leased", reasonLeaseAlive},
		{"job-unknown", reasonJobUnknown},
	}
	for _, tc := range cases {
		item := terminalGCItemFor(t, report, dirs[tc.job])
		if item.Reason != tc.reason {
			t.Errorf("%s reason = %q, want %q", tc.job, item.Reason, tc.reason)
		}
		want := TerminalGCWouldRemove
		if tc.reason != "" {
			want = TerminalGCKept
		}
		if item.Outcome != want {
			t.Errorf("%s outcome = %q, want %q", tc.job, item.Outcome, want)
		}
	}
	if report.WouldRemove != 1 || report.Kept != 5 {
		t.Fatalf("counts = would remove %d kept %d, want 1/5", report.WouldRemove, report.Kept)
	}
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

func TestCollectTerminalWorktreesKeepsMismatchedMarker(t *testing.T) {
	repo, base, mgr := terminalGCTestRepo(t)
	wt := terminalGCTestWorktree(t, mgr, "job-mismatch")
	if err := writeWorktreeMarker(wt.Dir, repo, "job-mismatch", "another-branch", wt.BaseSHA()); err != nil {
		t.Fatal(err)
	}
	report, err := CollectTerminalWorktrees(t.Context(), TerminalGCOptions{
		BaseDir: base, RepoRoot: repo, OlderThan: 0, DryRun: true,
		Jobs: terminalGCLookup(map[string]JobSnapshot{"job-mismatch": {ID: "job-mismatch", Terminal: true, FinishedAt: time.Now().Add(-time.Hour)}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if item := terminalGCItemFor(t, report, wt.Dir); item.Reason != reasonAmbiguousEvidence {
		t.Fatalf("reason = %q, want %q", item.Reason, reasonAmbiguousEvidence)
	}
}

func TestCollectTerminalWorktreesLegacyBranchEvidence(t *testing.T) {
	repo, base, mgr := terminalGCTestRepo(t)
	wt := terminalGCTestWorktree(t, mgr, "job-legacy")
	gitdir, _ := worktreeGitdir(wt.Dir)
	if err := os.Remove(filepath.Join(gitdir, worktreeMarkerName)); err != nil {
		t.Fatal(err)
	}
	evidenceDir := filepath.Join(repo, ".pandorx", "worktrees")
	if err := os.MkdirAll(evidenceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(evidenceDir, "job-legacy.branch"), []byte(wt.Branch+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	jobs := terminalGCLookup(map[string]JobSnapshot{"job-legacy": {ID: "job-legacy", Terminal: true, FinishedAt: time.Now().Add(-time.Hour)}})
	opts := TerminalGCOptions{BaseDir: base, RepoRoot: repo, DryRun: true, Jobs: jobs}
	report, err := CollectTerminalWorktrees(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if item := terminalGCItemFor(t, report, wt.Dir); item.Outcome != TerminalGCWouldRemove || item.JobID != "job-legacy" {
		t.Fatalf("item = %+v, want a candidate for job-legacy", item)
	}

	if err := os.WriteFile(filepath.Join(evidenceDir, "job-other.branch"), []byte(wt.Branch+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	report, err = CollectTerminalWorktrees(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if item := terminalGCItemFor(t, report, wt.Dir); item.Reason != reasonAmbiguousEvidence {
		t.Fatalf("two jobs on one branch: reason = %q, want ambiguous", item.Reason)
	}
}

func TestCollectTerminalWorktreesPersistsPatchAndBranchBeforeRemoval(t *testing.T) {
	repo, base, mgr := terminalGCTestRepo(t)
	wt := terminalGCTestWorktree(t, mgr, "job-dirty")
	if err := os.WriteFile(filepath.Join(wt.Dir, "README.md"), []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt.Dir, "new.txt"), []byte("new\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A previous patch of the same job must never be overwritten.
	patchDir := filepath.Join(repo, ".pandorx", "worktrees")
	if err := os.MkdirAll(patchDir, 0o755); err != nil {
		t.Fatal(err)
	}
	previous := filepath.Join(patchDir, "job-dirty.patch")
	if err := os.WriteFile(previous, []byte("previous evidence\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := TerminalGCOptions{
		BaseDir: base, RepoRoot: repo, DryRun: false,
		Jobs: terminalGCLookup(map[string]JobSnapshot{"job-dirty": {ID: "job-dirty", State: "failed", Terminal: true, FinishedAt: time.Now().Add(-time.Hour)}}),
	}
	report, err := CollectTerminalWorktrees(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	item := terminalGCItemFor(t, report, wt.Dir)
	if item.Outcome != TerminalGCRemoved || item.Patch == "" || item.Patch == previous {
		t.Fatalf("item = %+v, want a removed worktree with a new patch", item)
	}
	if _, err := os.Stat(wt.Dir); !os.IsNotExist(err) {
		t.Fatalf("worktree still present: %v", err)
	}
	if out := runGitCmd(t, repo, "branch", "--list", wt.Branch); !strings.Contains(out, wt.Branch) {
		t.Fatalf("branch %q must be kept, got %q", wt.Branch, out)
	}
	patch, err := os.ReadFile(item.Patch)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"README.md", "new.txt"} {
		if !strings.Contains(string(patch), want) {
			t.Errorf("patch does not contain %s:\n%s", want, patch)
		}
	}
	branch, err := os.ReadFile(filepath.Join(patchDir, "job-dirty.branch"))
	if err != nil || strings.TrimSpace(string(branch)) != wt.Branch {
		t.Fatalf("branch evidence = %q, %v; want %q", branch, err, wt.Branch)
	}
	if kept, err := os.ReadFile(previous); err != nil || string(kept) != "previous evidence\n" {
		t.Fatalf("previous patch was overwritten: %q, %v", kept, err)
	}

	report, err = CollectTerminalWorktrees(t.Context(), opts)
	if err != nil || len(report.Items) != 0 {
		t.Fatalf("rerun = %+v, %v; want a no-op", report, err)
	}
}

func TestCollectTerminalWorktreesPersistFailureKeepsWorktree(t *testing.T) {
	repo, base, mgr := terminalGCTestRepo(t)
	wt := terminalGCTestWorktree(t, mgr, "job-readonly")
	runtimeDir := filepath.Join(repo, ".pandorx")
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(runtimeDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(runtimeDir, 0o755) })
	report, err := CollectTerminalWorktrees(t.Context(), TerminalGCOptions{
		BaseDir: base, RepoRoot: repo, DryRun: false,
		Jobs: terminalGCLookup(map[string]JobSnapshot{"job-readonly": {ID: "job-readonly", Terminal: true, FinishedAt: time.Now().Add(-time.Hour)}}),
	})
	if err == nil {
		t.Fatal("a persistence failure must be reported")
	}
	if item := terminalGCItemFor(t, report, wt.Dir); item.Outcome != TerminalGCFailed || item.Reason != reasonPersistFailed {
		t.Fatalf("item = %+v, want a failed persistence", item)
	}
	if _, statErr := os.Stat(wt.Dir); statErr != nil {
		t.Fatalf("worktree must be kept: %v", statErr)
	}
}

func TestCollectTerminalWorktreesKeepsNoEvidenceTicketAndMain(t *testing.T) {
	repo, base, mgr := terminalGCTestRepo(t)
	noEvidence := terminalGCTestWorktree(t, mgr, "job-no-evidence")
	gitdir, _ := worktreeGitdir(noEvidence.Dir)
	if err := os.Remove(filepath.Join(gitdir, worktreeMarkerName)); err != nil {
		t.Fatal(err)
	}
	ticketDir := filepath.Join(base, "project", "ticket-slug")
	ticketWT, err := mgr.CreateWithOptions(t.Context(), WorktreeOptions{
		JobID: "job-ticket", Task: "ticket work", TicketID: "ticket-slug", Directory: ticketDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	jobs := terminalGCLookup(map[string]JobSnapshot{
		"job-no-evidence": {ID: "job-no-evidence", Terminal: true, FinishedAt: time.Now().Add(-time.Hour)},
		"job-ticket":      {ID: "job-ticket", Terminal: true, FinishedAt: time.Now().Add(-time.Hour)},
	})
	report, err := CollectTerminalWorktrees(t.Context(), TerminalGCOptions{BaseDir: base, RepoRoot: repo, DryRun: true, Jobs: jobs})
	if err != nil {
		t.Fatal(err)
	}
	if item := terminalGCItemFor(t, report, noEvidence.Dir); item.Reason != reasonNoJobEvidence {
		t.Fatalf("no evidence reason = %q", item.Reason)
	}
	if item := terminalGCItemFor(t, report, ticketWT.Dir); item.Reason != reasonOutsideBaseDir {
		t.Fatalf("ticket reason = %q, want outside_base_dir", item.Reason)
	}
	if _, err := os.Stat(repo); err != nil {
		t.Fatalf("main worktree must stay: %v", err)
	}
}

func TestCollectTerminalWorktreesDoesNotFollowSymlink(t *testing.T) {
	repo, base, mgr := terminalGCTestRepo(t)
	wt := terminalGCTestWorktree(t, mgr, "job-link")
	real := wt.Dir + "-real"
	if err := os.Rename(wt.Dir, real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, wt.Dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Remove(wt.Dir)
		_ = os.Rename(real, wt.Dir)
		_ = wt.Cleanup(context.Background())
	})
	report, err := CollectTerminalWorktrees(t.Context(), TerminalGCOptions{
		BaseDir: base, RepoRoot: repo, DryRun: true,
		Jobs: terminalGCLookup(map[string]JobSnapshot{"job-link": {ID: "job-link", Terminal: true, FinishedAt: time.Now().Add(-time.Hour)}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if item := terminalGCItemFor(t, report, wt.Dir); item.Reason != reasonSymlink {
		t.Fatalf("reason = %q, want symlink", item.Reason)
	}
	if _, err := os.Stat(real); err != nil {
		t.Fatalf("target must stay: %v", err)
	}
}

func TestCollectTerminalWorktreesConcurrentRuns(t *testing.T) {
	repo, base, mgr := terminalGCTestRepo(t)
	wt := terminalGCTestWorktree(t, mgr, "job-concurrent")
	opts := TerminalGCOptions{
		BaseDir: base, RepoRoot: repo, DryRun: false,
		Jobs: terminalGCLookup(map[string]JobSnapshot{"job-concurrent": {ID: "job-concurrent", Terminal: true, FinishedAt: time.Now().Add(-time.Hour)}}),
	}
	var wg sync.WaitGroup
	reports := make([]TerminalGCReport, 2)
	errs := make([]error, 2)
	for i := range reports {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			reports[i], errs[i] = CollectTerminalWorktrees(t.Context(), opts)
		}(i)
	}
	wg.Wait()
	removed := 0
	for i := range reports {
		if errs[i] != nil {
			t.Fatalf("run %d: %v", i, errs[i])
		}
		removed += reports[i].Removed
	}
	if removed == 0 {
		t.Fatal("no run reported the removal")
	}
	if _, err := os.Stat(wt.Dir); !os.IsNotExist(err) {
		t.Fatalf("worktree still present: %v", err)
	}
	if out := runGitCmd(t, repo, "branch", "--list", wt.Branch); !strings.Contains(out, wt.Branch) {
		t.Fatalf("branch %q must survive the race, got %q", wt.Branch, out)
	}
}
