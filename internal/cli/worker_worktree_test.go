package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/delegation"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"github.com/yan2005dris-afk/pandorx/internal/pdd"
	"github.com/yan2005dris-afk/pandorx/internal/project"
	"github.com/yan2005dris-afk/pandorx/internal/provider/mock"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	"github.com/yan2005dris-afk/pandorx/internal/storage"
	"github.com/yan2005dris-afk/pandorx/internal/worktree"
)

// initGitRepo creates a git repository with one commit and returns its root.
// It also clears any leaked GIT_* environment variables (e.g., GIT_DIR,
// GIT_WORK_TREE, GIT_INDEX_FILE) so that production code paths like
// WorktreeManager.Create() do not inherit a hook context and accidentally
// operate on the parent repository.
func initGitRepo(t *testing.T) string {
	t.Helper()
	clearGitEnvForTest(t)
	dir := t.TempDir()
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "config", "user.email", "test@pandorx.local")
	runGit(t, dir, "config", "user.name", "Pandorx Test")
	runGit(t, dir, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("base\n"), 0o600); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "init")
	return dir
}

// clearGitEnvForTest unsets GIT_* environment variables for the current test
// process so that production code paths (which do not scrub the environment)
// do not inherit a hook context and accidentally operate on the parent repo.
func clearGitEnvForTest(t *testing.T) {
	t.Helper()
	// Capture the list first; os.Unsetenv modifies the environment in place.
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
	t.Cleanup(func() {
		// Restore is not needed: the test process exits after all tests,
		// and restoring would require knowing the original values.
	})
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	// Scrub GIT_* environment variables so that git invocations in temp
	// repos do not inherit the hook context (GIT_DIR, GIT_WORK_TREE,
	// GIT_INDEX_FILE, etc.) and accidentally operate on the parent repo.
	cmd.Env = scrubGitEnv(os.Environ())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// scrubGitEnv returns env minus any variable whose name starts with "GIT_".
// It keeps the rest of the environment intact so that PATH, HOME, etc.
// remain available to the child process.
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

// wtDirForJobWithTask returns the expected worktree directory for a job that
// has task metadata. The directory name uses the semantic slug derived from
// the branch name (e.g., "pandorx-feat-write-a-marker-jobisolated").
func wtDirForJobWithTask(repo, jobID, task string) string {
	ctx := context.Background()
	account := worktree.NewWorktreeManager(repo).ResolveGitAccount(ctx)
	branch := worktree.SynthesizeBranchName(account, worktree.WorktreeOptions{
		JobID: jobID,
		Task:  task,
	})
	prefix := sanitizeForWorktree(storage.ProjectPrefix(repo))
	dirName := sanitizeForWorktree(branch + "-" + jobID)
	uniqueSuffix := sanitizeForWorktree(jobID)
	if prefix != "" && !strings.HasPrefix(strings.ToLower(dirName), strings.ToLower(prefix)+"-") {
		combined := prefix + "-" + dirName
		if len(combined) <= 80 {
			dirName = combined
		} else {
			midBudget := 80 - len(prefix) - len(uniqueSuffix) - 2
			mid := strings.TrimSuffix(dirName, "-"+uniqueSuffix)
			if midBudget > 0 && len(mid) > midBudget {
				mid = strings.TrimRight(mid[:midBudget], "-.")
			}
			dirName = prefix + "-" + mid + "-" + uniqueSuffix
		}
	}
	return filepath.Join(worktree.DefaultWorktreeBaseDirForTest(), dirName)
}

func sanitizeForWorktree(id string) string {
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	name := strings.Trim(b.String(), "-.")
	if name == "" {
		name = "job"
	}
	if len(name) > 80 {
		name = name[:80]
	}
	return name
}

func TestWorktreeCreatesAndPrunesCleanWorktree(t *testing.T) {
	ctx := context.Background()
	repo := initGitRepo(t)

	wt, err := worktree.NewWorktreeManager(repo).Create(ctx, "job-clean")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// Worktree lives outside the repo, under os.TempDir()/pandorx/worktrees/
	wantDir := filepath.Join(worktree.DefaultWorktreeBaseDirForTest(), storage.ProjectPrefix(repo)+"-job-clean")
	if wt.Dir != wantDir {
		t.Fatalf("worktree dir = %q, want %q", wt.Dir, wantDir)
	}
	if wt.Branch != "worktree/job-clean" {
		t.Fatalf("branch = %q, want worktree/job-clean", wt.Branch)
	}
	if _, err := os.Stat(filepath.Join(wt.Dir, "README.md")); err != nil {
		t.Fatalf("worktree does not carry HEAD: %v", err)
	}

	if err := wt.Cleanup(ctx); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if _, err := os.Stat(wt.Dir); !os.IsNotExist(err) {
		t.Fatalf("worktree still exists at %q", wt.Dir)
	}
	if got := runGit(t, repo, "branch", "--list", "worktree/job-clean"); strings.TrimSpace(got) != "" {
		t.Fatalf("branch of a clean worktree was kept: %q", got)
	}
}

func TestWorktreePersistsChangesOnBranch(t *testing.T) {
	ctx := context.Background()
	repo := initGitRepo(t)

	wt, err := worktree.NewWorktreeManager(repo).Create(ctx, "job-changed")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt.Dir, "marker.txt"), []byte("isolated work\n"), 0o600); err != nil {
		t.Fatalf("write marker: %v", err)
	}
	changed, err := wt.HasChanges(ctx)
	if err != nil || !changed {
		t.Fatalf("HasChanges = %v, %v; want true", changed, err)
	}

	if err := wt.Cleanup(ctx); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "marker.txt")); !os.IsNotExist(err) {
		t.Fatal("the parent workspace was mutated by the job")
	}
	got := runGit(t, repo, "show", "worktree/job-changed:marker.txt")
	if strings.TrimSpace(got) != "isolated work" {
		t.Fatalf("branch does not carry the work: %q", got)
	}
	// Patches stay in the repo so they travel with the project.
	if _, err := os.Stat(filepath.Join(repo, ".pandorx", "worktrees", "job-changed.patch")); err != nil {
		t.Fatalf("patch not persisted: %v", err)
	}
	if _, err := os.Stat(wt.Dir); !os.IsNotExist(err) {
		t.Fatalf("worktree still exists at %q", wt.Dir)
	}
}

func TestWorktreeCheckpointKeepsTheWorkOfTheJob(t *testing.T) {
	ctx := context.Background()
	repo := initGitRepo(t)

	wt, err := worktree.NewWorktreeManager(repo).Create(ctx, "job-checkpoint")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt.Dir, "marker.txt"), []byte("checkpointed work\n"), 0o600); err != nil {
		t.Fatalf("write marker: %v", err)
	}

	if err := wt.Checkpoint(ctx, "pandorx: checkpoint before review lineage-1"); err != nil {
		t.Fatalf("checkpoint: %v", err)
	}

	// The work is committed on the branch of the job.
	got := runGit(t, repo, "show", "worktree/job-checkpoint:marker.txt")
	if strings.TrimSpace(got) != "checkpointed work" {
		t.Fatalf("the checkpoint did not carry the work: %q", got)
	}
	subject := strings.TrimSpace(runGit(t, repo, "log", "-1", "--format=%s", "worktree/job-checkpoint"))
	if subject != "pandorx: checkpoint before review lineage-1" {
		t.Fatalf("checkpoint subject = %q", subject)
	}

	// A checkpointed job still changed something: the tree is clean against
	// HEAD, but the work belongs to the job and must survive the cleanup.
	changed, err := wt.HasChanges(ctx)
	if err != nil {
		t.Fatalf("has changes: %v", err)
	}
	if !changed {
		t.Fatal("a checkpointed job was reported as unchanged")
	}

	// The cleanup of a checkpointed job keeps the branch with the work.
	if err := wt.Cleanup(ctx); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if got := runGit(t, repo, "show", "worktree/job-checkpoint:marker.txt"); strings.TrimSpace(got) != "checkpointed work" {
		t.Fatalf("the cleanup threw away the checkpointed work: %q", got)
	}
}

func TestWorktreeCheckpointOfAnUnchangedJobIsNotAnError(t *testing.T) {
	ctx := context.Background()
	repo := initGitRepo(t)

	wt, err := worktree.NewWorktreeManager(repo).Create(ctx, "job-unchanged")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := wt.Checkpoint(ctx, "pandorx: checkpoint before review lineage-2"); err != nil {
		t.Fatalf("checkpoint of an unchanged job: %v", err)
	}
	// Nothing was committed: the job changed nothing.
	if got := runGit(t, repo, "log", "-1", "--format=%s", "worktree/job-unchanged"); strings.TrimSpace(got) != "init" {
		t.Fatalf("an unchanged job was checkpointed: %q", got)
	}
}

func TestWorktreePreserveKeepsTheWorkAndTheDirectory(t *testing.T) {
	ctx := context.Background()
	repo := initGitRepo(t)

	wt, err := worktree.NewWorktreeManager(repo).Create(ctx, "job-preserved")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt.Dir, "marker.txt"), []byte("preserved work\n"), 0o600); err != nil {
		t.Fatalf("write marker: %v", err)
	}

	if err := wt.Preserve(ctx); err != nil {
		t.Fatalf("preserve: %v", err)
	}

	// The work is committed on the branch.
	if got := runGit(t, repo, "show", "worktree/job-preserved:marker.txt"); strings.TrimSpace(got) != "preserved work" {
		t.Fatalf("the preserved work is not on the branch: %q", got)
	}
	// The directory stays on disk.
	if _, err := os.Stat(wt.Dir); err != nil {
		t.Fatalf("the worktree of the failed job was removed: %v", err)
	}
	// The patch and the branch name are written in the repo so they travel with the project.
	if _, err := os.Stat(filepath.Join(repo, ".pandorx", "worktrees", "job-preserved.patch")); err != nil {
		t.Fatalf("patch not written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".pandorx", "worktrees", "job-preserved.branch")); err != nil {
		t.Fatalf("branch name not written: %v", err)
	}
}

// TestWorkerExecuteJobWithoutGitWorkspaceKeepsTheWorkInTheWorkspace covers the
// workspace that is not a git repository. There is no worktree to preserve and
// no branch to commit on: the job runs against the shared workspace and its
// work stays there. The worker must not fail the job over the missing
// worktree, and it must say that the worktree was skipped.
func TestWorkerExecuteJobWithoutGitWorkspaceKeepsTheWorkInTheWorkspace(t *testing.T) {
	ctx := context.Background()
	// A plain directory: not a git repository.
	workspace := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)

	dbPath := filepath.Join(workspace, ".pandorx", "pandorx.db")
	{
		sink, err := runner.Open(dbPath)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		for _, id := range []string{"implementer", "reviewer"} {
			_ = sink.RegisterAgentProfile(ctx, capabilities.AgentProfile{ID: id, Version: "1.0.0", Provider: "mock", Model: "a-model", Description: "test fixture"})
		}
		_ = sink.Close()
	}

	cmd := &cobra.Command{}
	stderr := &bytes.Buffer{}
	cmd.SetErr(stderr)
	cfg, _, closeFn, err := BuildDelegationConfig(cmd, DelegationOptions{
		DBPath: dbPath, WorkspaceDir: workspace,
		Providers:  []runner.Provider{&workspaceWritingProvider{inner: mock.New()}},
		WarnPrefix: "test",
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer closeFn()
	cfg.Authorization = allowAuth{}

	jobSvc := jobs.NewService(cfg.Jobs)
	job := &jobs.DelegateJob{ID: "job-no-git", RequireReviewApproval: new(bool), Role: "implementer", Task: "write a marker", Provider: "mock", Model: "a-model"}
	if err := jobSvc.Enqueue(ctx, job); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := jobSvc.Claim(ctx, "w", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("claim: %v %+v", err, claimed)
	}

	if err := executeJob(ctx, cmd, cfg, jobSvc, claimed, time.Minute); err != nil {
		t.Fatalf("execute: %v", err)
	}

	done, err := jobSvc.Get(ctx, claimed.ID)
	if err != nil || done.State != string(jobs.DelegateJobDone) {
		t.Fatalf("job state = %+v err %v", done, err)
	}

	// The work landed in the shared workspace: without a repository there is
	// nowhere else for it to be.
	if _, err := os.Stat(filepath.Join(workspace, "worktree-marker.txt")); err != nil {
		t.Fatalf("the work of the job is not in the workspace: %v", err)
	}
	// The worker said that the worktree was skipped, so nobody waits for a
	// preserved branch that does not exist.
	if !strings.Contains(stderr.String(), "worktree=skipped") {
		t.Fatalf("the worker did not report the skipped worktree: %q", stderr.String())
	}
}

func TestWorktreeIgnoresMaterializedPandorxArtifacts(t *testing.T) {
	ctx := context.Background()
	repo := initGitRepo(t)

	wt, err := worktree.NewWorktreeManager(repo).Create(ctx, "job-artifacts")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	dir := filepath.Join(wt.Dir, ".pandorx", "outputs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "step.md"), []byte("bookkeeping\n"), 0o600); err != nil {
		t.Fatalf("write artifact: %v", err)
	}
	changed, err := wt.HasChanges(ctx)
	if err != nil {
		t.Fatalf("HasChanges: %v", err)
	}
	if changed {
		t.Fatal("materialized artifacts counted as work")
	}
	if err := wt.Cleanup(ctx); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if got := runGit(t, repo, "branch", "--list", "worktree/job-artifacts"); strings.TrimSpace(got) != "" {
		t.Fatalf("branch kept for bookkeeping-only worktree: %q", got)
	}
}

func TestWorktreeNonGitWorkspaceReturnsErrNotGitRepository(t *testing.T) {
	dir := t.TempDir()
	_, err := worktree.NewWorktreeManager(dir).Create(context.Background(), "job-nogit")
	if !errors.Is(err, worktree.ErrNotGitRepository) {
		t.Fatalf("err = %v, want ErrNotGitRepository", err)
	}
}

// workspaceWritingProvider writes a marker file into the workspace it is
// handed, proving which directory the job really executes in.
type workspaceWritingProvider struct {
	inner   runner.Provider
	inspect func(runner.ProviderRequest)
}

func (p *workspaceWritingProvider) Name() string { return "mock" }

func (p *workspaceWritingProvider) ReadsWorkspace() bool {
	return runner.ProviderReadsWorkspace(p.inner)
}

func (p *workspaceWritingProvider) Complete(ctx context.Context, req runner.ProviderRequest) (runner.ProviderResponse, error) {
	if p.inspect != nil {
		p.inspect(req)
	}
	if err := os.WriteFile(filepath.Join(req.WorkspaceDir, "worktree-marker.txt"), []byte("written in isolation\n"), 0o600); err != nil {
		return runner.ProviderResponse{}, err
	}
	return p.inner.Complete(ctx, req)
}

func (p *workspaceWritingProvider) CountChangedLines(orig, corr string) int {
	return p.inner.CountChangedLines(orig, corr)
}

func TestWorkerExecuteJobRunsInIsolatedWorktree(t *testing.T) {
	for _, slug := range []string{"", "sqlite-only"} {
		name := slug
		if name == "" {
			name = "without-ticket"
		}
		t.Run(name, func(t *testing.T) { testWorkerExecuteJobRunsInIsolatedWorktree(t, slug) })
	}
}

func testWorkerExecuteJobRunsInIsolatedWorktree(t *testing.T, slug string) {
	ctx := t.Context()
	const planBody = "# Board-only plan\nS1: write a marker from an isolated worktree."
	repo := initGitRepo(t)
	home := t.TempDir()
	t.Setenv("HOME", home)

	dbPath := filepath.Join(repo, ".pandorx", "pandorx.db")
	{
		sink, err := runner.Open(dbPath)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		for _, id := range []string{"implementer", "reviewer"} {
			_ = sink.RegisterAgentProfile(ctx, capabilities.AgentProfile{ID: id, Version: "1.0.0", Provider: "mock", Model: "a-model", Description: "test fixture"})
		}
		if slug != "" {
			_, err = pdd.NewBoardStoreSQLite(sink.DB()).UpsertTask(ctx, pdd.Task{
				Slug: slug, Title: "Board-only plan", PlanMarkdown: planBody, Status: pdd.TaskStatusProgress,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("Local context"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		_ = sink.Close()
	}

	cmd := &cobra.Command{}
	cmd.SetErr(&mockWriter{})
	provider := &workspaceWritingProvider{inner: mock.New()}
	var prompts []runner.ProviderRequest
	var promptMu sync.Mutex
	if slug != "" {
		provider.inspect = func(req runner.ProviderRequest) {
			promptMu.Lock()
			defer promptMu.Unlock()
			prompts = append(prompts, req)
		}
	}
	cfg, _, closeFn, err := BuildDelegationConfig(cmd, DelegationOptions{
		DBPath: dbPath, WorkspaceDir: repo,
		Providers:  []runner.Provider{provider},
		WarnPrefix: "test",
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer closeFn()
	cfg.Authorization = allowAuth{}

	jobSvc := jobs.NewService(cfg.Jobs)
	queued, err := delegation.DelegationService(cfg).Execute(ctx, delegation.DelegateRequest{
		Role: "implementer", Task: "write a marker", Ticket: slug, Background: true, RequireReviewApproval: new(bool),
	})
	if err != nil || queued.JobID == "" {
		t.Fatalf("enqueue: %+v, %v", queued, err)
	}
	claimed, err := jobSvc.Claim(ctx, "w", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("claim: %v %+v", err, claimed)
	}

	if err := executeJob(ctx, cmd, cfg, jobSvc, claimed, time.Minute); err != nil {
		t.Fatalf("execute: %v", err)
	}

	if slug != "" {
		if len(prompts) < 2 {
			t.Fatalf("expected implementer and review prompts, got %d", len(prompts))
		}
		for _, req := range prompts {
			if req.WorkspaceDir == repo || !strings.Contains(req.Prompt, "pandorx task show '"+slug+"' --workspace '"+repo+"' --db '"+dbPath+"' --json") {
				t.Fatalf("incorrect worktree or project plan reference: %s, %s", req.WorkspaceDir, req.Prompt)
			}
			if !strings.Contains(req.Prompt, "pandorx memory search") || strings.Contains(req.Prompt, planBody) || strings.Contains(req.Prompt, "Read the ticket before you start") {
				t.Fatalf("expected SQLite context by reference: %s", req.Prompt)
			}
		}
	}
	done, err := jobSvc.Get(ctx, claimed.ID)
	if err != nil || done.State != string(jobs.DelegateJobDone) {
		t.Fatalf("job state = %+v err %v", done, err)
	}
	if _, err := os.Stat(filepath.Join(repo, "worktree-marker.txt")); !os.IsNotExist(err) {
		t.Fatal("the job mutated the parent workspace instead of the worktree")
	}
	expectedBranch := worktree.SynthesizeBranchName(worktree.NewWorktreeManager(repo).ResolveGitAccount(ctx), worktree.WorktreeOptions{
		JobID:    claimed.ID,
		Task:     claimed.Task,
		TicketID: claimed.TicketID,
	})
	got := runGit(t, repo, "show", expectedBranch+":worktree-marker.txt")
	if strings.TrimSpace(got) != "written in isolation" {
		t.Fatalf("branch does not carry the isolated work: %q", got)
	}
	// Worktree dir is outside the repo now; verify it was removed.
	wtDir := filepath.Join(worktree.DefaultWorktreeBaseDirForTest(), sanitizeForWorktree(expectedBranch+"-"+claimed.ID))
	if _, err := os.Stat(wtDir); !os.IsNotExist(err) {
		t.Fatal("the worktree was not removed after the job")
	}

	if slug != "" {
		prompts = nil
		svc := delegation.DelegationService(cfg)
		paused, err := svc.Execute(ctx, delegation.DelegateRequest{
			Role: "implementer", Task: "write a marker in the foreground", Ticket: slug,
		})
		if err != nil || paused.LineageID == "" || paused.State != "awaiting_review_approval" {
			t.Fatalf("expected foreground delegation to pause for review: %+v, %v", paused, err)
		}
		review, err := svc.Execute(ctx, delegation.DelegateRequest{
			Role: "implementer", TargetID: paused.LineageID, ReviewDecision: "approve",
		})
		if err != nil || review.State != "approved" {
			t.Fatalf("expected resumed review to approve: %+v, %v", review, err)
		}
		if len(prompts) < 2 {
			t.Fatalf("expected foreground implementer and resumed review prompts, got %d", len(prompts))
		}
		for _, req := range prompts {
			if !strings.Contains(req.Prompt, "pandorx task show '"+slug+"'") || strings.Contains(req.Prompt, planBody) {
				t.Fatalf("foreground delegation lost the SQLite plan reference: %s", req.Prompt)
			}
		}
	}
}

// failingReviewProvider writes a marker file but fails, simulating a failure in review.
type failingReviewProvider struct {
	inner       runner.Provider
	reviewError error
	workCalls   int
	reviewCalls int
}

func (p *failingReviewProvider) Name() string { return "mock" }

func (p *failingReviewProvider) Complete(ctx context.Context, req runner.ProviderRequest) (runner.ProviderResponse, error) {
	if req.Lens != "" || len(req.Lenses) > 0 {
		p.reviewCalls++
		if p.reviewError != nil {
			return runner.ProviderResponse{}, p.reviewError
		}
		return p.inner.Complete(ctx, req)
	}
	p.workCalls++
	if err := os.WriteFile(filepath.Join(req.WorkspaceDir, "failure-marker.txt"), []byte("work preserved before review failure\n"), 0o600); err != nil {
		return runner.ProviderResponse{}, err
	}
	return p.inner.Complete(ctx, req)
}

func (p *failingReviewProvider) CountChangedLines(orig, corr string) int {
	return p.inner.CountChangedLines(orig, corr)
}

func TestWorkerExecuteJobPreservesWorktreeOnFailure(t *testing.T) {
	ctx := context.Background()
	repo := initGitRepo(t)
	home := t.TempDir()
	t.Setenv("HOME", home)

	dbPath := filepath.Join(repo, ".pandorx", "pandorx.db")
	{
		sink, err := runner.Open(dbPath)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		for _, id := range []string{"implementer", "reviewer"} {
			_ = sink.RegisterAgentProfile(ctx, capabilities.AgentProfile{ID: id, Version: "1.0.0", Provider: "mock", Model: "a-model", Description: "test fixture"})
		}
		_ = sink.Close()
	}

	cmd := &cobra.Command{}
	cmd.SetErr(&mockWriter{})
	cfg, _, closeFn, err := BuildDelegationConfig(cmd, DelegationOptions{
		DBPath: dbPath, WorkspaceDir: repo,
		Providers:  []runner.Provider{&failingReviewProvider{inner: mock.New(), reviewError: errors.New("reviewer rejected credentials")}},
		WarnPrefix: "test",
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer closeFn()
	cfg.Authorization = allowAuth{}

	// Use PersistentStrategy so the worktree directory is preserved on
	// failure. The default EphemeralPruneStrategy always removes the
	// directory, which is the correct behavior for WSL2/Linux but not
	// what this test validates.
	cfg.WorktreeStrategy = &worktree.PersistentStrategy{}

	jobSvc := jobs.NewService(cfg.Jobs)
	job := &jobs.DelegateJob{ID: "job-failed-review", RequireReviewApproval: new(bool), Role: "implementer", Task: "write and fail review", Provider: "mock", Model: "a-model"}
	if err := jobSvc.Enqueue(ctx, job); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := jobSvc.Claim(ctx, "w", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("claim: %v %+v", err, claimed)
	}

	execErr := executeJob(ctx, cmd, cfg, jobSvc, claimed, time.Minute)
	if execErr == nil {
		t.Fatal("expected executeJob to fail when reviewer fails, got nil")
	}

	// Verify the worktree directory is preserved (outside the repo)
	wtDir := wtDirForJobWithTask(repo, claimed.ID, job.Task)
	if _, err := os.Stat(wtDir); os.IsNotExist(err) {
		t.Fatalf("worktree directory was not preserved on failure: %q", wtDir)
	}

	// Verify the branch is preserved and carries the work
	branchName := worktree.SynthesizeBranchName(worktree.NewWorktreeManager(repo).ResolveGitAccount(ctx), worktree.WorktreeOptions{
		JobID: claimed.ID,
		Task:  job.Task,
	})
	got := runGit(t, repo, "branch", "--list", branchName)
	if strings.TrimSpace(got) == "" {
		t.Fatalf("branch %q was deleted on failure", branchName)
	}

	// Verify the marker file was committed and can be read from the branch
	content := runGit(t, repo, "show", branchName+":failure-marker.txt")
	if strings.TrimSpace(content) != "work preserved before review failure" {
		t.Fatalf("branch does not carry the preserved work: %q", content)
	}

	// Verify .patch and .branch metadata exist in the repo
	patchFile := filepath.Join(repo, ".pandorx", "worktrees", claimed.ID+".patch")
	if _, err := os.Stat(patchFile); err != nil {
		t.Fatalf("expected .patch file at %q: %v", patchFile, err)
	}
	branchFile := filepath.Join(repo, ".pandorx", "worktrees", claimed.ID+".branch")
	if _, err := os.Stat(branchFile); err != nil {
		t.Fatalf("expected .branch file at %q: %v", branchFile, err)
	}
}

func TestWorkerTicketJobRetainsWorktreeAfterSuccess(t *testing.T) {
	tests := []struct {
		name       string
		ticketID   string
		baseBranch string
		keep       bool
	}{
		{name: "ticket worktree persists", ticketID: "ticket-retained", baseBranch: "develop", keep: true},
		{name: "job without ticket is cleaned", keep: false},
		{name: "ticket without base branch is cleaned", ticketID: "ticket-transient", keep: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			repo := initGitRepo(t)
			if tc.baseBranch != "" {
				bare := filepath.Join(t.TempDir(), "origin.git")
				if err := os.MkdirAll(bare, 0o700); err != nil {
					t.Fatalf("mkdir bare origin: %v", err)
				}
				runGit(t, bare, "init", "--bare", "-q")
				runGit(t, repo, "remote", "add", "origin", bare)
				runGit(t, repo, "push", "-q", "origin", "HEAD:refs/heads/"+tc.baseBranch)
			}

			home := t.TempDir()
			t.Setenv("HOME", home)
			worktreeRoot := t.TempDir()
			t.Setenv("PANDORX_WORKTREE_DIR", worktreeRoot)
			dbPath := filepath.Join(repo, ".pandorx", "pandorx.db")
			{
				sink, err := runner.Open(dbPath)
				if err != nil {
					t.Fatalf("open: %v", err)
				}
				for _, id := range []string{"implementer", "reviewer"} {
					if err := sink.RegisterAgentProfile(ctx, capabilities.AgentProfile{ID: id, Version: "1.0.0", Provider: "mock", Model: "a-model", Description: "test fixture"}); err != nil {
						t.Fatalf("register %s: %v", id, err)
					}
				}
				_ = sink.Close()
			}

			cmd := &cobra.Command{}
			cmd.SetErr(&mockWriter{})
			cfg, _, closeFn, err := BuildDelegationConfig(cmd, DelegationOptions{
				DBPath: dbPath, WorkspaceDir: repo, Providers: []runner.Provider{mock.New()}, WarnPrefix: "test",
			})
			if err != nil {
				t.Fatalf("build: %v", err)
			}
			defer closeFn()
			cfg.Authorization = allowAuth{}
			cfg.WorktreeStrategy = &worktree.EphemeralPruneStrategy{}
			if tc.ticketID != "" {
				if _, err := cfg.Board.Record(ctx, &project.WorkLogEntry{
					ID: tc.ticketID, Kind: project.WorkKindTask, Title: "retain ticket worktree",
					Status: project.WorkStatusOpen, Role: "implementer",
				}); err != nil {
					t.Fatalf("record ticket: %v", err)
				}
			}

			jobSvc := jobs.NewService(cfg.Jobs)
			job := &jobs.DelegateJob{
				ID: "job-retention", TicketID: tc.ticketID, BaseBranch: tc.baseBranch,
				RequireReviewApproval: new(bool), Role: "implementer", Task: "verify retained worktree",
				Provider: "mock", Model: "a-model",
			}
			if err := jobSvc.Enqueue(ctx, job); err != nil {
				t.Fatalf("enqueue: %v", err)
			}
			claimed, err := jobSvc.Claim(ctx, "w", time.Minute)
			if err != nil || claimed == nil {
				t.Fatalf("claim: %v %+v", err, claimed)
			}
			if err := executeJob(ctx, cmd, cfg, jobSvc, claimed, time.Minute); err != nil {
				t.Fatalf("execute: %v", err)
			}

			branch := worktree.SynthesizeBranchName(worktree.NewWorktreeManager(repo).ResolveGitAccount(ctx), worktree.WorktreeOptions{
				JobID: claimed.ID, Task: claimed.Task, TicketID: claimed.TicketID,
			})
			worktreeDir := wtDirForJobWithTask(repo, claimed.ID, claimed.Task)
			if tc.keep {
				branch = worktree.TicketBranchName(tc.ticketID, claimed.Task)
				worktreeDir, err = storage.TicketWorktreePath(repo, tc.ticketID)
				if err != nil {
					t.Fatalf("ticket worktree path: %v", err)
				}
			}
			if _, err := os.Stat(worktreeDir); tc.keep && err != nil {
				t.Fatalf("ticket worktree was not retained at %q: %v", worktreeDir, err)
			} else if !tc.keep && !os.IsNotExist(err) {
				t.Fatalf("worktree for job without ticket should be removed, stat err=%v", err)
			}
			branchOutput := strings.TrimSpace(runGit(t, repo, "branch", "--list", branch))
			if tc.keep && branchOutput == "" {
				t.Fatalf("ticket branch %q was deleted", branch)
			}
			if !tc.keep && branchOutput != "" {
				t.Fatalf("branch %q for job without ticket should be deleted, got %q", branch, branchOutput)
			}
		})
	}
}

func TestWorkerCanResumeReviewAfterQuotaFailure(t *testing.T) {
	ctx := context.Background()
	repo := initGitRepo(t)
	home := t.TempDir()
	t.Setenv("HOME", home)

	dbPath := filepath.Join(repo, ".pandorx", "pandorx.db")
	{
		sink, err := runner.Open(dbPath)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		for _, id := range []string{"implementer", "reviewer"} {
			_ = sink.RegisterAgentProfile(ctx, capabilities.AgentProfile{ID: id, Version: "1.0.0", Provider: "mock", Model: "a-model", Description: "test fixture"})
		}
		_ = sink.Close()
	}

	provider := &failingReviewProvider{inner: mock.New(), reviewError: errors.New("simulated reviewer quota 429 failure")}
	cmd := &cobra.Command{}
	cmd.SetErr(&mockWriter{})
	cfg, _, closeFn, err := BuildDelegationConfig(cmd, DelegationOptions{
		DBPath: dbPath, WorkspaceDir: repo,
		Providers:  []runner.Provider{provider},
		WarnPrefix: "test",
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer closeFn()
	cfg.Authorization = allowAuth{}

	jobSvc := jobs.NewService(cfg.Jobs)
	job := &jobs.DelegateJob{ID: "job-failed-review", RequireReviewApproval: new(bool), Role: "implementer", Task: "write and fail review", Provider: "mock", Model: "a-model"}
	if err := jobSvc.Enqueue(ctx, job); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := jobSvc.Claim(ctx, "w", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("claim: %v %+v", err, claimed)
	}

	if err := executeJob(ctx, cmd, cfg, jobSvc, claimed, time.Minute); err != nil {
		t.Fatal(err)
	}
	paused, err := cfg.Jobs.Get(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if paused.State != string(jobs.DelegateJobAwaitingReviewApproval) || !strings.Contains(paused.Output, "429") {
		t.Fatalf("expected paused job with provider diagnosis: %+v", paused)
	}
	lineage, err := cfg.Sink.Load(ctx, paused.LineageID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(lineage.ReviewWorktree, "failure-marker.txt")); err != nil {
		t.Fatalf("worktree must survive the pause: %v", err)
	}

	provider.reviewError = nil
	out, err := delegation.DelegationService(cfg).Execute(ctx, delegation.DelegateRequest{
		Role: "implementer", Task: job.Task, TargetID: paused.LineageID, ReviewDecision: "approve",
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.State != "approved" || out.LineageID != paused.LineageID || provider.workCalls != 1 {
		t.Fatalf("expected approval of the original work without rerunning it: %+v, work calls %d", out, provider.workCalls)
	}
	done, err := cfg.Jobs.Get(ctx, job.ID)
	if err != nil || done.State != string(jobs.DelegateJobDone) {
		t.Fatalf("the original job did not complete: %+v, %v", done, err)
	}
}

type failingPauseRepository struct{ jobs.JobRepository }

func (r failingPauseRepository) StartAttempt(ctx context.Context, lease jobs.Lease, startedAt time.Time) error {
	lifecycle, ok := r.JobRepository.(jobs.AttemptLifecycleRepository)
	if !ok {
		return jobs.ErrAttemptLifecycleUnavailable
	}
	return lifecycle.StartAttempt(ctx, lease, startedAt)
}

func (r failingPauseRepository) VerifyLease(ctx context.Context, lease jobs.Lease) error {
	verifier, ok := r.JobRepository.(jobs.LeaseVerifier)
	if !ok {
		return jobs.ErrLeaseVerificationUnavailable
	}
	return verifier.VerifyLease(ctx, lease)
}

func (r failingPauseRepository) PauseAwaitingReview(context.Context, jobs.Lease, string, string, string) error {
	return os.ErrPermission
}

func TestWorkerHonorsQueuedReviewApproval(t *testing.T) {
	require := true
	for _, tc := range []struct {
		name         string
		option       *bool
		decision     string
		pauseFailure bool
	}{
		{"omitted", nil, "approve", false},
		{"explicit true", &require, "reject", false},
		{"explicit false", new(bool), "", false},
		{"pause store failure", nil, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			repo := initGitRepo(t)
			home := t.TempDir()
			t.Setenv("HOME", home)

			dbPath := filepath.Join(repo, ".pandorx", "pandorx.db")
			{
				sink, err := runner.Open(dbPath)
				if err != nil {
					t.Fatalf("open: %v", err)
				}
				for _, id := range []string{"implementer", "reviewer"} {
					_ = sink.RegisterAgentProfile(ctx, capabilities.AgentProfile{ID: id, Version: "1.0.0", Provider: "mock", Model: "a-model", Description: "test fixture"})
				}
				_ = sink.Close()
			}

			provider := &failingReviewProvider{inner: mock.New()}
			cmd := &cobra.Command{}
			cmd.SetErr(&mockWriter{})
			cfg, _, closeFn, err := BuildDelegationConfig(cmd, DelegationOptions{
				DBPath: dbPath, WorkspaceDir: repo,
				Providers:  []runner.Provider{provider},
				WarnPrefix: "test",
			})
			if err != nil {
				t.Fatalf("build: %v", err)
			}
			defer closeFn()
			cfg.Authorization = allowAuth{}

			queued, err := delegation.DelegationService(cfg).Execute(ctx, delegation.DelegateRequest{
				Role: "implementer", Task: "write for review", Background: true, RequireReviewApproval: tc.option,
			})
			if err != nil {
				t.Fatal(err)
			}
			svc := jobs.NewService(cfg.Jobs)
			job, err := svc.Claim(ctx, "w", time.Minute)
			if err != nil || job == nil || job.ID != queued.JobID {
				t.Fatalf("claim: %+v, %v", job, err)
			}
			if tc.pauseFailure {
				svc = jobs.NewService(failingPauseRepository{cfg.Jobs})
			}
			err = executeJob(ctx, cmd, cfg, svc, job, time.Minute)
			if tc.pauseFailure {
				if !errors.Is(err, os.ErrPermission) || provider.reviewCalls != 0 {
					t.Fatalf("failed checkpoint should report the write error without running review: %v", err)
				}
				wt := wtDirForJobWithTask(repo, job.ID, job.Task)
				if _, err := os.Stat(filepath.Join(wt, "failure-marker.txt")); err != nil {
					t.Fatalf("worktree lost after failing to pause: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			result, err := cfg.Jobs.Get(ctx, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.decision == "" {
				if result.State != "done" || provider.reviewCalls == 0 {
					t.Fatalf("explicit auto-review did not run: %+v, %d lenses", result, provider.reviewCalls)
				}
				return
			}
			if result.State != "awaiting_review_approval" || provider.reviewCalls != 0 {
				t.Fatalf("job did not pause before review: %+v, %d lenses", result, provider.reviewCalls)
			}
			lineage, err := cfg.Sink.Load(ctx, result.LineageID)
			if err != nil || lineage == nil || lineage.ReviewJobID != job.ID || lineage.ReviewWorktree == "" {
				t.Fatalf("checkpoint did not retain workspace and job: %+v, %v", lineage, err)
			}
			out, err := delegation.DelegationService(cfg).Execute(ctx, delegation.DelegateRequest{
				Role: job.Role, Task: job.Task, TargetID: result.LineageID, ReviewDecision: tc.decision,
			})
			want := "approved"
			if tc.decision == "reject" {
				want = "invalidated"
			}
			if err != nil || out.State != want || out.LineageID != result.LineageID || provider.workCalls != 1 {
				t.Fatalf("resume did not preserve the original work: %+v, %v", out, err)
			}
			done, err := cfg.Jobs.Get(ctx, job.ID)
			if err != nil || done.State != "done" || done.LineageID != result.LineageID {
				t.Fatalf("original job did not complete: %+v, %v", done, err)
			}
			if (tc.decision == "reject") != (provider.reviewCalls == 0) {
				t.Fatalf("unexpected reviewer calls: %d", provider.reviewCalls)
			}
		})
	}
}

// initGitRepoIgnoringPandorxData creates a repository that ignores the
// runtime data of pandorx, the way the repository of pandorx itself does. The
// staging of the work of a job must not fail because of it: the work of a job
// is the deliverable, and the bookkeeping is not.
func initGitRepoIgnoringPandorxData(t *testing.T) string {
	t.Helper()
	dir := initGitRepo(t)
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".pandorx/\n"), 0o600); err != nil {
		t.Fatalf("write gitignore: %v", err)
	}
	runGit(t, dir, "add", ".gitignore")
	runGit(t, dir, "commit", "-q", "-m", "ignore the runtime data")
	return dir
}

// writePandorxRuntimeData writes the runtime data that pandorx keeps inside
// the worktree while a job runs.
func writePandorxRuntimeData(t *testing.T, dir string) {
	t.Helper()
	runtime := filepath.Join(dir, ".pandorx", "outputs")
	if err := os.MkdirAll(runtime, 0o700); err != nil {
		t.Fatalf("mkdir runtime data: %v", err)
	}
	if err := os.WriteFile(filepath.Join(runtime, "step.md"), []byte("bookkeeping\n"), 0o600); err != nil {
		t.Fatalf("write runtime data: %v", err)
	}
}

// TestTheCheckpointWorksOnARepositoryThatIgnoresItsRuntimeData covers the
// failure that lost the work of a delegated job: the staging of the work
// failed with "the following paths are ignored by one of your .gitignore
// files" because the pathspec that excluded .pandorx turned the ignored
// directory into an error. The checkpoint of a job must work on a repository
// that ignores its own runtime data.
func TestTheCheckpointWorksOnARepositoryThatIgnoresItsRuntimeData(t *testing.T) {
	ctx := context.Background()
	repo := initGitRepoIgnoringPandorxData(t)

	wt, err := worktree.NewWorktreeManager(repo).Create(ctx, "job-ignored")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt.Dir, "marker.txt"), []byte("work of the job\n"), 0o600); err != nil {
		t.Fatalf("write marker: %v", err)
	}
	// The runtime data of pandorx lives inside the worktree while the job
	// runs. Its presence is what made the staging fail.
	writePandorxRuntimeData(t, wt.Dir)

	if err := wt.Checkpoint(ctx, "pandorx: checkpoint before review lineage-ignored"); err != nil {
		t.Fatalf("checkpoint on a repository that ignores .pandorx: %v", err)
	}

	got := runGit(t, repo, "show", "worktree/job-ignored:marker.txt")
	if strings.TrimSpace(got) != "work of the job" {
		t.Fatalf("the checkpoint did not carry the work: %q", got)
	}
}

// TestThePreserveWorksOnARepositoryThatIgnoresItsRuntimeData covers the same
// failure in the path of a failed job: the preservation of the work stages it,
// and the staging must not fail because the repository ignores .pandorx.
func TestThePreserveWorksOnARepositoryThatIgnoresItsRuntimeData(t *testing.T) {
	ctx := context.Background()
	repo := initGitRepoIgnoringPandorxData(t)

	wt, err := worktree.NewWorktreeManager(repo).Create(ctx, "job-ignored-preserve")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt.Dir, "marker.txt"), []byte("work of the job\n"), 0o600); err != nil {
		t.Fatalf("write marker: %v", err)
	}
	writePandorxRuntimeData(t, wt.Dir)

	if err := wt.Preserve(ctx); err != nil {
		t.Fatalf("preserve on a repository that ignores .pandorx: %v", err)
	}

	got := runGit(t, repo, "show", "worktree/job-ignored-preserve:marker.txt")
	if strings.TrimSpace(got) != "work of the job" {
		t.Fatalf("the preserved work is not on the branch: %q", got)
	}
	// Patch stays in the repo so it travels with the project.
	if _, err := os.Stat(filepath.Join(repo, ".pandorx", "worktrees", "job-ignored-preserve.patch")); err != nil {
		t.Fatalf("patch not written: %v", err)
	}
}

type askingProvider struct{ runner.Provider }

func (p askingProvider) Complete(ctx context.Context, req runner.ProviderRequest) (runner.ProviderResponse, error) {
	path := filepath.Join(req.WorkspaceDir, "partial.txt")
	if strings.Contains(req.Prompt, "[User Answer to Previous Question]") {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != "partial" || !strings.Contains(req.Prompt, `["A,B","C"]`) {
			return runner.ProviderResponse{}, errors.New("missing edits or selected answers")
		}
		return p.Provider.Complete(ctx, req)
	}
	if err := os.WriteFile(path, []byte("partial"), 0600); err != nil {
		return runner.ProviderResponse{}, err
	}
	return runner.ProviderResponse{Output: `PANDORX_NEEDS_INPUT {"question":"Which items?","options":[{"label":"A,B","recommended":true},{"label":"C"}],"multi_select":true}`}, nil
}

func TestWorkerResumesPartialEditsAfterRestart(t *testing.T) {
	ctx := context.Background()
	repo := initGitRepo(t)
	t.Setenv("HOME", t.TempDir())
	dbPath := filepath.Join(repo, ".pandorx", "pandorx.db")
	sink, err := runner.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"implementer", "reviewer"} {
		if err := sink.RegisterAgentProfile(ctx, capabilities.AgentProfile{ID: id, Version: "1.0.0", Provider: "mock", Model: "a-model", Description: "test"}); err != nil {
			t.Fatal(err)
		}
	}
	sink.Close()
	cmd := &cobra.Command{}
	var jobID, lineageID string
	for attempt := 0; attempt < 2; attempt++ {
		cfg, _, closeFn, err := BuildDelegationConfig(cmd, DelegationOptions{DBPath: dbPath, WorkspaceDir: repo, Providers: []runner.Provider{askingProvider{mock.New()}}})
		if err != nil {
			t.Fatal(err)
		}
		cfg.Authorization = allowAuth{}
		cfg.Runner = nil
		service := delegation.DelegationService(cfg)
		if attempt == 0 {
			out, err := service.Execute(ctx, delegation.DelegateRequest{Role: "implementer", Task: "edit partial", Background: true})
			if err != nil {
				t.Fatal(err)
			}
			jobID = out.JobID
		} else {
			job, err := cfg.Jobs.Get(ctx, jobID)
			if err != nil || job.Question != "Which items?" || !job.MultiSelect || len(job.Options) != 2 || !job.Options[0].Recommended {
				t.Fatalf("lost question: %+v %v", job, err)
			}
			req := delegation.DelegateRequest{TargetID: jobID, SelectedOptions: []string{"A,B", "bad"}}
			if _, err := service.Execute(ctx, req); err == nil {
				t.Fatal("invalid answer accepted")
			}
			req.SelectedOptions = []string{"A,B", "C"}
			results := make(chan error, 2)
			for range 2 {
				go func() { _, err := service.Execute(ctx, req); results <- err }()
			}
			// Both calls carry the same derived command id: one applies it and
			// the other replays it, so both are accepted exactly once.
			if first, second := <-results, <-results; first != nil || second != nil {
				t.Fatalf("idempotent answers = %v, %v; want both accepted", first, second)
			}
		}
		jobs := jobs.NewService(cfg.Jobs)
		job, err := jobs.Claim(ctx, "test", time.Minute)
		if err != nil || job == nil {
			t.Fatalf("claim: %v", err)
		}
		if err := executeJob(ctx, cmd, cfg, jobs, job, time.Minute); err != nil {
			t.Fatal(err)
		}
		got, err := jobs.Get(ctx, jobID)
		if err != nil {
			t.Fatal(err)
		}
		if attempt == 0 {
			if got.State != "needs_input" {
				t.Fatalf("state %s", got.State)
			}
			lineageID = got.LineageID
		} else if got.State != "awaiting_review_approval" || got.LineageID != lineageID {
			t.Fatalf("wrong resumed job: %+v", got)
		}
		closeFn()
	}
}
