package worktree

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initTestGitRepo(t *testing.T) string {
	t.Helper()
	runFlowClearGitEnvForTest(t)
	dir := t.TempDir()
	runGitCmd(t, dir, "init", "-q")
	runGitCmd(t, dir, "config", "user.email", "test@pandorx.local")
	runGitCmd(t, dir, "config", "user.name", "Pandorx Test")
	runGitCmd(t, dir, "config", "commit.gpgsign", "false")
	runGitCmd(t, dir, "remote", "add", "origin", "https://github.com/yan2005dris-afk/pandorx.git")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("base\n"), 0o600); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGitCmd(t, dir, "add", ".")
	runGitCmd(t, dir, "commit", "-q", "-m", "init")
	return dir
}

// clearGitEnvForTest unsets GIT_* environment variables for the current test
// process so that production code paths do not inherit a hook context.
func runFlowClearGitEnvForTest(t *testing.T) {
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

func runGitCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	// Run git directly with a scrubbed environment so that test repos do not
	// inherit GIT_* variables from a hook context (GIT_DIR, GIT_WORK_TREE,
	// GIT_INDEX_FILE, etc.) and accidentally operate on the parent repo.
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = runFlowScrubGitEnv(os.Environ())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// scrubGitEnv returns env minus any variable whose name starts with "GIT_".
func runFlowScrubGitEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		key := e[:strings.IndexByte(e, '=')]
		if !strings.HasPrefix(key, "GIT_") {
			out = append(out, e)
		}
	}
	return out
}

func TestWorktreeNamingWithOptions(t *testing.T) {
	ctx := context.Background()
	repo := initTestGitRepo(t)

	mgr := NewWorktreeManager(repo)

	t.Run("creates branch with account type and task", func(t *testing.T) {
		wt, err := mgr.CreateWithOptions(ctx, WorktreeOptions{
			JobID: "job-1795006595384147594",
			Task:  "Implementar el Centralized Memory Engine",
		})
		if err != nil {
			t.Fatalf("create with options: %v", err)
		}
		defer func() { _ = wt.Cleanup(ctx) }()

		wantBranch := "yan2005dris-afk/feat/implementar-el-centralized-memory-engine-17950065"
		if wt.Branch != wantBranch {
			t.Errorf("branch = %q, want %q", wt.Branch, wantBranch)
		}

		// Verify branch exists in git
		branches := runGitCmd(t, repo, "branch", "--list", wantBranch)
		if strings.TrimSpace(branches) == "" {
			t.Errorf("expected branch %q to exist in repository", wantBranch)
		}
	})

	t.Run("creates fix branch with ticket", func(t *testing.T) {
		wt, err := mgr.CreateWithOptions(ctx, WorktreeOptions{
			JobID:    "job-22334455",
			TicketID: "fix-worktree-naming",
			Task:     "Fix bug in git branch resolution",
		})
		if err != nil {
			t.Fatalf("create with options: %v", err)
		}
		defer func() { _ = wt.Cleanup(ctx) }()

		wantBranch := "yan2005dris-afk/fix/fix-worktree-naming-22334455"
		if wt.Branch != wantBranch {
			t.Errorf("branch = %q, want %q", wt.Branch, wantBranch)
		}
	})

	t.Run("legacy create retains backwards compatibility", func(t *testing.T) {
		wt, err := mgr.Create(ctx, "job-legacy")
		if err != nil {
			t.Fatalf("create legacy: %v", err)
		}
		defer func() { _ = wt.Cleanup(ctx) }()

		wantBranch := "worktree/job-legacy"
		if wt.Branch != wantBranch {
			t.Errorf("branch = %q, want %q", wt.Branch, wantBranch)
		}
	})
}

func TestTicketWorktreeUsesFetchedBaseAndExplicitBranch(t *testing.T) {
	for _, test := range []struct {
		name       string
		ticketSlug string
		task       string
		resume     bool
		wantErr    string
		wantBranch string
	}{
		{name: "create from origin base", ticketSlug: "ticket-slug", task: "implement ticket", wantBranch: "feat/ticket-slug"},
		{name: "existing branch fails clearly", ticketSlug: "ticket-slug", task: "implement ticket", wantErr: "already exists", wantBranch: "feat/ticket-slug"},
		{name: "resume existing worktree", ticketSlug: "ticket-slug", task: "implement ticket", resume: true, wantBranch: "feat/ticket-slug"},
		{name: "fix ticket branch", ticketSlug: "fix-ticket", task: "Fix the ticket", wantBranch: "fix/fix-ticket"},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			repo := initTestGitRepo(t)
			bare := filepath.Join(t.TempDir(), "origin.git")
			if err := os.MkdirAll(bare, 0o755); err != nil {
				t.Fatal(err)
			}
			runGitCmd(t, bare, "init", "--bare", "-q")
			runGitCmd(t, repo, "branch", "-M", "develop")
			runGitCmd(t, repo, "remote", "set-url", "origin", bare)
			runGitCmd(t, repo, "push", "-u", "origin", "develop")
			baseSHA := strings.TrimSpace(runGitCmd(t, repo, "rev-parse", "origin/develop"))
			if err := os.WriteFile(filepath.Join(repo, "local-only.txt"), []byte("not on origin\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			runGitCmd(t, repo, "add", "local-only.txt")
			runGitCmd(t, repo, "commit", "-q", "-m", "local commit after base")

			mgr := NewWorktreeManager(repo)
			opts := WorktreeOptions{
				JobID: "job-ticket-1", TicketID: test.ticketSlug, Task: test.task,
				BaseBranch: "develop", BranchName: TicketBranchName(test.ticketSlug, test.task), Directory: filepath.Join(t.TempDir(), "project", test.ticketSlug),
			}
			first, err := mgr.CreateWithOptions(ctx, opts)
			if err != nil {
				t.Fatalf("create ticket worktree: %v", err)
			}
			if first.BaseSHA() != baseSHA {
				t.Errorf("base SHA = %q, want fetched origin/develop %q", first.BaseSHA(), baseSHA)
			}
			if first.Branch != test.wantBranch || first.Dir != opts.Directory {
				t.Fatalf("worktree = branch %q at %q, want %q at %q", first.Branch, first.Dir, test.wantBranch, opts.Directory)
			}

			if test.wantErr != "" {
				_, err := mgr.CreateWithOptions(ctx, opts)
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Fatalf("duplicate create error = %v, want %q", err, test.wantErr)
				}
				return
			}
			if test.resume {
				opts.Resume = true
				resumed, err := mgr.CreateWithOptions(ctx, opts)
				if err != nil {
					t.Fatalf("resume ticket worktree: %v", err)
				}
				if resumed.Dir != first.Dir || resumed.Branch != first.Branch {
					t.Fatalf("resumed worktree = %+v, want existing %q/%q", resumed, first.Dir, first.Branch)
				}
			}
		})
	}
}
