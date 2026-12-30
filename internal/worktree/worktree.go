package worktree

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/yan2005dris-afk/pandorx/internal/storage"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ErrNotGitRepository is returned when the workspace a worker was asked to
// isolate is not inside a git work tree. Callers fall back to the workspace
// itself: a delegation that reads no repository cannot be isolated from one.
var ErrNotGitRepository = errors.New("run_flow: the workspace is not a git repository")

// The paths of the git commands that read and stage the work of a job.
//
// The two commands need different paths, and the difference is the whole
// point of this helper:
//
//   - "git status" tolerates the pathspec ":(exclude).pandorx" and uses it to
//     leave the runtime bookkeeping of pandorx out of the state of the job.
//   - "git add" does NOT tolerate it: when the directory is ignored by a
//     .gitignore, git refuses the whole command with "the following paths are
//     ignored by one of your .gitignore files" and stages nothing. The
//     repository of pandorx ignores .pandorx/ already, and git skips the
//     ignored paths on its own, so the exclusion there is redundant and
//     harmful.
//
// The exclusion that was left out of "git add" is the one that made the
// checkpoint of a job fail on a repository that ignores its runtime data, and
// with it the work of the job.
//
// The paths are built here instead of being spelled out at each call site, so
// that a future exclusion is added in one place and never as an empty
// argument, which git rejects as an invalid pathspec.
func StatusPaths() []string {
	return []string{"--", ".", ":(exclude).pandorx"}
}

// stagePaths are the paths that "git add" stages. The runtime bookkeeping
// directory .pandorx/ is excluded from staging so that internal artifacts
// (patches, metadata, worker logs) are never committed to the branch.
//
// The exclusion relies on .gitignore: every workspace repository ignores
// .pandorx/ and git add skips ignored paths automatically. This is the
// correct mechanism because a pathspec like ":(exclude).pandorx" makes
// git add fail when the directory is ignored.
func stagePaths() []string {
	return []string{"--", "."}
}

// WorktreeManager creates one isolated git worktree per background job.
//
// A worktree lives under the external worktree base directory (default:
// os.TempDir()/"pandorx"/"worktrees", overridable via PANDORX_WORKTREE_DIR)
// and branches off the HEAD the repository had when the job started. The
// worker runs the delegated flow inside it, so two jobs never write the same
// tree. When the job changed the worktree, cleanup keeps the branch (and
// writes a patch) as the durable record of the work; when it changed nothing,
// cleanup removes both the worktree and the branch.
type WorktreeManager struct {
	workspaceDir string
	run          func(ctx context.Context, dir string, args ...string) ([]byte, error)
	strategy     WorktreeStrategy
}

// JobWorktree is the isolated worktree of one background job.
type JobWorktree struct {
	// Dir is the directory the delegated agents work in.
	Dir string

	// Branch is the git branch the worktree was created on. It survives
	// cleanup when the job left changes behind.
	Branch string

	manager  *WorktreeManager
	jobID    string
	repoRoot string
	baseSHA  string
}

// NewWorktreeManager builds a manager for the given workspace directory.
// It defaults to an environment-aware strategy (DetectStrategy).
func NewWorktreeManager(workspaceDir string) *WorktreeManager {
	if strings.TrimSpace(workspaceDir) == "" {
		workspaceDir = "."
	}
	m := &WorktreeManager{workspaceDir: workspaceDir, run: runGitForFlow}
	m.strategy = DetectStrategy("")
	return m
}

// SetStrategy overrides the worktree lifecycle strategy. When not set,
// NewWorktreeManager defaults to DetectStrategy.
func (m *WorktreeManager) SetStrategy(strategy WorktreeStrategy) {
	if strategy != nil {
		m.strategy = strategy
	}
}

// Strategy returns the current worktree strategy, or the default if none
// was explicitly set.
func (m *WorktreeManager) Strategy() WorktreeStrategy {
	if m.strategy == nil {
		m.strategy = DetectStrategy("")
	}
	return m.strategy
}

// Create adds a worktree for jobID branched off the current HEAD and returns
// it. A workspace that is not a git repository yields ErrNotGitRepository.
func (m *WorktreeManager) Create(ctx context.Context, jobID string) (*JobWorktree, error) {
	return m.CreateWithOptions(ctx, WorktreeOptions{JobID: jobID})
}

// CreateWithOptions adds an isolated worktree formatted as [account]/[type]/[task].
func (m *WorktreeManager) CreateWithOptions(ctx context.Context, opts WorktreeOptions) (*JobWorktree, error) {
	id := strings.TrimSpace(opts.JobID)
	if id == "" {
		return nil, errors.New("run_flow: a worktree needs a job id")
	}

	root, err := m.repoRoot(ctx)
	if err != nil {
		return nil, err
	}

	baseRef := "HEAD"
	if baseBranch := strings.TrimSpace(opts.BaseBranch); baseBranch != "" {
		if _, err := m.run(ctx, root, "check-ref-format", "--branch", baseBranch); err != nil {
			return nil, fmt.Errorf("run_flow: invalid base branch %q", baseBranch)
		}
		ref := "refs/remotes/origin/" + baseBranch
		refspec := "+refs/heads/" + baseBranch + ":" + ref
		if _, err := m.run(ctx, root, "fetch", "origin", refspec); err != nil {
			return nil, fmt.Errorf("run_flow: update origin/%s: %w", baseBranch, err)
		}
		baseRef = ref
	}
	baseSHA, err := m.revParse(ctx, root, baseRef)
	if err != nil {
		return nil, fmt.Errorf("run_flow: resolve base %q: %w", baseRef, err)
	}

	branchSlug := sanitizeWorktreeName(id)
	var dirName string
	if strings.TrimSpace(opts.Task) != "" || strings.TrimSpace(opts.TicketID) != "" {
		// Use the semantic slug derived from the branch name and suffix the job ID
		// to guarantee isolated unique directories even when tasks share identical prefix words.
		account := opts.Account
		if strings.TrimSpace(account) == "" {
			account = m.ResolveGitAccount(ctx)
		}
		branch := SynthesizeBranchName(account, opts)
		dirName = sanitizeWorktreeName(branch + "-" + id)
	} else {
		dirName = branchSlug
	}
	projectPrefix := sanitizeWorktreeName(storage.ProjectPrefix(root))
	dirName = prefixWorktreeDirName(projectPrefix, dirName, branchSlug)
	var dir string
	if strings.TrimSpace(opts.Directory) != "" {
		dir, err = filepath.Abs(opts.Directory)
		if err != nil {
			return nil, fmt.Errorf("run_flow: resolve the ticket worktree directory: %w", err)
		}
	} else {
		baseDir := defaultWorktreeBaseDir()
		if m.strategy != nil {
			baseDir = m.strategy.ResolveBaseDir(ctx, root)
		}
		dir = filepath.Join(baseDir, dirName)
	}

	account := opts.Account
	if strings.TrimSpace(account) == "" {
		account = m.ResolveGitAccount(ctx)
	}

	var branch string
	if strings.TrimSpace(opts.BranchName) != "" {
		branch = strings.TrimSpace(opts.BranchName)
		if _, err := m.run(ctx, root, "check-ref-format", "--branch", branch); err != nil {
			return nil, fmt.Errorf("run_flow: invalid ticket branch %q", branch)
		}
	} else if strings.TrimSpace(opts.Task) != "" || strings.TrimSpace(opts.TicketID) != "" {
		branch = SynthesizeBranchName(account, opts)
	} else {
		// When called with only JobID (e.g. legacy callers / unit tests without task metadata)
		branch = "worktree/" + branchSlug
	}

	if m.branchExists(ctx, root, branch) {
		if strings.TrimSpace(opts.BranchName) != "" {
			if !opts.Resume {
				return nil, fmt.Errorf("run_flow: branch %q already exists; pass --resume to reuse it", branch)
			}
			return m.resumeTicketWorktree(ctx, root, dir, branch, baseRef, id)
		}
		// Retried jobs keep the same id; a fresh branch prevents a stale
		// branch from being reused as the base of the new work.
		branch = fmt.Sprintf("%s-%d", branch, time.Now().UnixNano())
	}
	if _, statErr := os.Stat(dir); statErr == nil {
		if strings.TrimSpace(opts.Directory) != "" {
			return nil, fmt.Errorf("run_flow: ticket worktree directory %q already exists; pass --resume to reuse it", dir)
		}
		// A directory left behind by an interrupted legacy job is not a
		// registered worktree the new attempt can reuse.
		if _, rmErr := m.run(ctx, root, "worktree", "remove", "--force", dir); rmErr != nil {
			_ = os.RemoveAll(dir)
		}
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return nil, fmt.Errorf("run_flow: create the worktrees directory: %w", err)
	}

	if _, err := m.run(ctx, root, "worktree", "add", "-b", branch, dir, baseSHA); err != nil {
		return nil, fmt.Errorf("run_flow: add the worktree of job %q: %w", id, err)
	}
	if err := writeWorktreeMarker(dir, root, id, branch, baseSHA); err != nil {
		fmt.Fprintf(os.Stderr, "run_flow: write the worktree marker of job %q: %v\n", id, err)
	}

	return &JobWorktree{
		Dir:      dir,
		Branch:   branch,
		manager:  m,
		jobID:    id,
		repoRoot: root,
		baseSHA:  baseSHA,
	}, nil
}

func (m *WorktreeManager) resumeTicketWorktree(ctx context.Context, root, dir, branch, baseRef, jobID string) (*JobWorktree, error) {
	list, err := m.registeredWorktrees(ctx, root)
	if err != nil {
		return nil, fmt.Errorf("run_flow: list worktrees while resuming %q: %w", branch, err)
	}
	for _, entry := range list {
		if entry.Branch != branch {
			continue
		}
		registeredDir := entry.Path
		if registeredDir != dir {
			return nil, fmt.Errorf("run_flow: branch %q is already checked out at %q", branch, registeredDir)
		}
		baseSHA, err := m.mergeBase(ctx, root, branch, baseRef)
		if err != nil {
			return nil, err
		}
		if err := writeWorktreeMarker(dir, root, jobID, branch, baseSHA); err != nil {
			fmt.Fprintf(os.Stderr, "run_flow: write the worktree marker of job %q: %v\n", jobID, err)
		}
		return &JobWorktree{Dir: dir, Branch: branch, manager: m, jobID: jobID, repoRoot: root, baseSHA: baseSHA}, nil
	}
	if _, err := os.Stat(dir); err == nil {
		return nil, fmt.Errorf("run_flow: ticket worktree directory %q exists but is not registered for branch %q", dir, branch)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("run_flow: inspect ticket worktree directory %q: %w", dir, err)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return nil, fmt.Errorf("run_flow: create the worktrees directory: %w", err)
	}
	if _, err := m.run(ctx, root, "worktree", "add", dir, branch); err != nil {
		return nil, fmt.Errorf("run_flow: resume worktree for branch %q: %w", branch, err)
	}
	baseSHA, err := m.mergeBase(ctx, root, branch, baseRef)
	if err != nil {
		return nil, err
	}
	if err := writeWorktreeMarker(dir, root, jobID, branch, baseSHA); err != nil {
		fmt.Fprintf(os.Stderr, "run_flow: write the worktree marker of job %q: %v\n", jobID, err)
	}
	return &JobWorktree{Dir: dir, Branch: branch, manager: m, jobID: jobID, repoRoot: root, baseSHA: baseSHA}, nil
}

func (m *WorktreeManager) mergeBase(ctx context.Context, root, branch, baseRef string) (string, error) {
	out, err := m.run(ctx, root, "merge-base", branch, baseRef)
	if err != nil {
		return "", fmt.Errorf("run_flow: resolve the merge base of %q and %q: %w", branch, baseRef, err)
	}
	return strings.TrimSpace(string(out)), nil
}

func (w *JobWorktree) BaseSHA() string { return w.baseSHA }

// ReopenInput verifies that the recorded path still names the registered job branch.
func (m *WorktreeManager) ReopenInput(ctx context.Context, jobID, dir, branch, base string) (*JobWorktree, error) {
	root, err := m.repoRoot(ctx)
	if err != nil {
		return nil, err
	}
	records, err := m.registeredWorktrees(ctx, root)
	if err != nil {
		return nil, err
	}
	for _, entry := range records {
		if entry.Path != dir || entry.Branch != branch || dir == root || base == "" {
			continue
		}
		if err := writeWorktreeMarker(dir, root, jobID, branch, base); err != nil {
			fmt.Fprintf(os.Stderr, "run_flow: write the worktree marker of job %q: %v\n", jobID, err)
		}
		return &JobWorktree{Dir: dir, Branch: branch, manager: m, jobID: jobID, repoRoot: root, baseSHA: base}, nil
	}
	return nil, fmt.Errorf("missing registered worktree for paused job %s", jobID)
}

// HasChanges reports whether the worktree differs from the commit it branched
// off. It includes tracked edits, staged edits and untracked files that are
// not ignored by the repository.
//
// The comparison is against the base commit and not against HEAD: a job that
// was checkpointed already committed its work, and that work still belongs to
// the job even though the tree is clean now. Comparing against HEAD would
// make the cleanup of a checkpointed job believe the job changed nothing.
func (w *JobWorktree) HasChanges(ctx context.Context) (bool, error) {
	if w == nil {
		return false, nil
	}
	out, err := w.manager.run(ctx, w.Dir, append([]string{"status", "--porcelain", "--untracked-files=normal"}, StatusPaths()...)...)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(string(out)) != "" {
		return true, nil
	}
	// The tree is clean against HEAD: the job committed its own work. The
	// question that matters now is whether that work differs from the base
	// the worktree branched off.
	return w.differsFromBase(ctx)
}

// differsFromBase reports whether the branch of the worktree carries commits
// or changes that the base commit did not have.
func (w *JobWorktree) differsFromBase(ctx context.Context) (bool, error) {
	if w.baseSHA == "" {
		return false, nil
	}
	head, err := w.manager.revParse(ctx, w.Dir, "HEAD")
	if err != nil {
		return false, err
	}
	if head != w.baseSHA {
		return true, nil
	}
	// Same commit, but the tree may still differ (a dirty index the status
	// already covered, or a change that was reverted).
	if _, err := w.manager.run(ctx, w.Dir, "diff", "--quiet", w.baseSHA, "HEAD"); err == nil {
		return false, nil
	} else {
		// git diff exits 1 when the trees differ.
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return true, nil
		}
		return false, err
	}
}

// Cleanup removes the worktree and prunes its metadata.
//
// When the job left changes behind, it commits them on the worktree branch,
// writes a patch and the branch name next to the worktrees directory, and
// keeps the branch: the work of a background job is not thrown away. When the
// job changed nothing, the branch is deleted too. Cleanup is best effort: a
// failure to delete the branch does not hide the removal of the worktree.
func (w *JobWorktree) Cleanup(ctx context.Context) error {
	if w == nil {
		return nil
	}
	if w.manager == nil {
		return nil
	}

	changes, statusErr := w.HasChanges(ctx)
	if statusErr != nil {
		// Without a reliable state the worktree is kept: removing it could
		// throw away work nobody has read.
		return fmt.Errorf("run_flow: read the state of the worktree of job %q: %w", w.jobID, statusErr)
	}

	if changes {
		if err := w.persist(ctx); err != nil {
			// The worktree still has to go: keep the error and remove it
			// anyway so the next attempt of the job is not blocked by a
			// leftover directory.
			removeErr := w.remove(ctx)
			return errors.Join(err, removeErr)
		}
	}

	if err := w.remove(ctx); err != nil {
		return err
	}

	if !changes {
		if _, err := w.manager.run(ctx, w.repoRoot, "branch", "-D", w.Branch); err != nil {
			return fmt.Errorf("run_flow: delete the branch %q of job %q: %w", w.Branch, w.jobID, err)
		}
	}
	return nil
}

// persist commits the changes of the job on its branch and writes the patch
// and the branch name next to the worktrees directory.
func (w *JobWorktree) persist(ctx context.Context) error {
	if _, err := w.manager.run(ctx, w.Dir, append([]string{"add", "-A"}, stagePaths()...)...); err != nil {
		return fmt.Errorf("run_flow: stage the work of job %q: %w", w.jobID, err)
	}
	// A provider may have committed its own work already; an empty commit is
	// not an error worth failing cleanup for.
	if _, err := w.manager.run(ctx, w.Dir,
		"-c", "user.name=pandorx worker",
		"-c", "user.email=pandorx@localhost",
		"commit", "--no-verify", "-m", "pandorx: work of background job "+w.jobID,
	); err != nil {
		// Nothing staged means the provider already committed. Any other
		// failure leaves the changes uncommitted, and the patch below still
		// records them.
		if head, headErr := w.manager.revParse(ctx, w.Dir, "HEAD"); headErr != nil || head == w.baseSHA {
			return fmt.Errorf("run_flow: commit the work of job %q: %w", w.jobID, err)
		}
	}

	patch, err := w.manager.run(ctx, w.Dir, "diff", "--binary", w.baseSHA, "HEAD")
	if err != nil {
		return fmt.Errorf("run_flow: read the diff of job %q: %w", w.jobID, err)
	}

	// Patches and metadata stay in the repo so they travel with the project.
	base := filepath.Join(w.repoRoot, ".pandorx", "worktrees")
	if err := os.MkdirAll(base, 0o755); err != nil {
		return fmt.Errorf("run_flow: create the worktrees directory: %w", err)
	}
	if err := os.WriteFile(filepath.Join(base, sanitizeWorktreeName(w.jobID)+".patch"), patch, 0o600); err != nil {
		return fmt.Errorf("run_flow: write the patch of job %q: %w", w.jobID, err)
	}
	if err := os.WriteFile(filepath.Join(base, sanitizeWorktreeName(w.jobID)+".branch"), []byte(w.Branch+"\n"), 0o600); err != nil {
		return fmt.Errorf("run_flow: write the branch of job %q: %w", w.jobID, err)
	}
	return nil
}

// remove deletes the worktree directory and prunes the metadata of the parent
// repository.
func (w *JobWorktree) remove(ctx context.Context) error {
	if _, err := w.manager.run(ctx, w.repoRoot, "worktree", "remove", "--force", w.Dir); err != nil {
		return fmt.Errorf("run_flow: remove the worktree of job %q: %w", w.jobID, err)
	}
	if _, err := w.manager.run(ctx, w.repoRoot, "worktree", "prune"); err != nil {
		return fmt.Errorf("run_flow: prune the worktrees of %q: %w", w.repoRoot, err)
	}
	return nil
}

// Preserve keeps the work of a failed job: the branch stays with the work
// committed on it, the directory stays on disk for inspection, and the patch
// and the branch name are written next to the worktrees directory.
//
// It is the counterpart of Cleanup for a job that did not finish: Cleanup
// throws away the branch when the job changed nothing, and here nothing is
// thrown away at all. The work of a job that failed in the review pass (a
// reviewer out of quota, a timeout, a network error) is the most expensive
// thing to lose, because the implementer already paid for it.
//
// The returned error reports a failure to persist the work. The worktree and
// the branch are kept in every case: a failed persistence must not delete the
// only copy of the work.
func (w *JobWorktree) Preserve(ctx context.Context) error {
	if w == nil {
		return nil
	}
	if w.manager == nil {
		return nil
	}

	changes, err := w.HasChanges(ctx)
	if err != nil {
		// The state of the worktree is unknown: keep everything, because
		// removing it could throw away work nobody has read.
		return fmt.Errorf("run_flow: read the state of the worktree of job %q: %w", w.jobID, err)
	}

	if !changes {
		// The job changed nothing: there is no work to preserve. The branch
		// is left in place so the job stays inspectable.
		return nil
	}

	// persist commits the work on the branch and writes the patch and the
	// branch name next to the worktrees directory.
	return w.persist(ctx)
}

// HandlePostJob delegates the post-job lifecycle to the manager's
// WorktreeStrategy. It is the unified entry point for success and failure
// paths: the strategy decides whether to prune, preserve, or delete.
//
// If the manager has no strategy set, it falls back to the legacy behavior:
// Cleanup on success, Preserve on failure.
func (w *JobWorktree) HandlePostJob(ctx context.Context, jobErr error) error {
	if w == nil || w.manager == nil {
		return nil
	}
	if w.manager.strategy != nil {
		return w.manager.strategy.PostJob(ctx, w, jobErr)
	}
	// Fallback: legacy behavior.
	if jobErr != nil {
		return w.Preserve(ctx)
	}
	return w.Cleanup(ctx)
}

// Checkpoint commits the work of the job on its branch without removing the
// worktree. It is the commit that lets a reviewer, or a human, read what the
// implementer produced even when the review pass never ran.
//
// A job that changed nothing is not an error: the caller continues.
func (w *JobWorktree) Checkpoint(ctx context.Context, message string) error {
	if w == nil || w.manager == nil {
		return nil
	}

	changes, err := w.HasChanges(ctx)
	if err != nil {
		return fmt.Errorf("run_flow: read the state of the worktree of job %q: %w", w.jobID, err)
	}
	if !changes {
		return nil
	}

	if _, err := w.manager.run(ctx, w.Dir, append([]string{"add", "-A"}, stagePaths()...)...); err != nil {
		return fmt.Errorf("run_flow: stage the work of job %q: %w", w.jobID, err)
	}

	if _, err := w.manager.run(ctx, w.Dir,
		"-c", "user.name=pandorx worker",
		"-c", "user.email=pandorx@localhost",
		"commit", "--no-verify", "-m", message,
	); err != nil {
		// A provider may have committed its own work already; an empty
		// commit is not worth failing the job for.
		if head, headErr := w.manager.revParse(ctx, w.Dir, "HEAD"); headErr != nil || head == w.baseSHA {
			return fmt.Errorf("run_flow: commit the checkpoint of job %q: %w", w.jobID, err)
		}
	}
	return nil
}

// repoRoot returns the root of the work tree the workspace belongs to.
func (m *WorktreeManager) repoRoot(ctx context.Context) (string, error) {
	out, err := m.run(ctx, m.workspaceDir, "rev-parse", "--is-inside-work-tree")
	if err != nil || strings.TrimSpace(string(out)) != "true" {
		return "", ErrNotGitRepository
	}
	out, err = m.run(ctx, m.workspaceDir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("run_flow: resolve the root of the work tree: %w", err)
	}
	root := strings.TrimSpace(string(out))
	if root == "" {
		return "", ErrNotGitRepository
	}
	return root, nil
}

// revParse resolves one revision in dir.
func (m *WorktreeManager) revParse(ctx context.Context, dir, revision string) (string, error) {
	out, err := m.run(ctx, dir, "rev-parse", "--verify", revision)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// branchExists reports whether the repository already has the branch.
func (m *WorktreeManager) branchExists(ctx context.Context, root, branch string) bool {
	_, err := m.run(ctx, root, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil
}

// runGit runs one git command in dir and returns its combined output.
func runGitForFlow(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

// defaultWorktreeBaseDir returns the root directory where worktrees are
// created. It honours the PANDORX_WORKTREE_DIR environment variable and
// falls back to the Pandorx storage root (~/.pandorx/worktrees). It used to be
// os.TempDir(), which on tmpfs systems holds whole checkouts in RAM.
func defaultWorktreeBaseDir() string {
	if dir := os.Getenv("PANDORX_WORKTREE_DIR"); strings.TrimSpace(dir) != "" {
		return dir
	}
	return filepath.Join(storage.DefaultStorageRoot(), "worktrees")
}

// DefaultWorktreeBaseDirForTest returns the worktree base directory for test
// assertions. It is the exported variant of defaultWorktreeBaseDir so tests
// in other packages can verify the expected path.
func DefaultWorktreeBaseDirForTest() string {
	return defaultWorktreeBaseDir()
}

// worktreeMarkerName is the file written inside the gitdir of a linked
// worktree to record the Job and branch it belongs to. The gitdir is outside
// the working tree, so the marker never pollutes the checkout, and
// `git worktree remove/prune` deletes it with the registration.
const worktreeMarkerName = "pandorx-job.json"

// worktreeMarkerSchema versions the marker. A reader that does not know the
// schema ignores the marker instead of guessing.
const worktreeMarkerSchema = "pandorx.worktree/v1"

// worktreeMarker is the durable evidence that maps one worktree to one Job.
type worktreeMarker struct {
	Schema    string `json:"schema"`
	JobID     string `json:"job_id"`
	Branch    string `json:"branch"`
	BaseSHA   string `json:"base_sha"`
	RepoRoot  string `json:"repo_root"`
	CreatedAt string `json:"created_at"`
}

// writeWorktreeMarker records the Job of a worktree in its gitdir. It is
// best-effort by contract: callers log the error and keep the Job running,
// and the GC treats a worktree without evidence as not removable.
func writeWorktreeMarker(dir, repoRoot, jobID, branch, baseSHA string) error {
	gitdir, ok := worktreeGitdir(dir)
	if !ok {
		return fmt.Errorf("worktree %q has no linked gitdir", dir)
	}
	if !pathWithin(filepath.Join(repoRoot, ".git", "worktrees"), gitdir) {
		return fmt.Errorf("gitdir %q is outside the worktrees of %q", gitdir, repoRoot)
	}
	marker := worktreeMarker{
		Schema:    worktreeMarkerSchema,
		JobID:     strings.TrimSpace(jobID),
		Branch:    strings.TrimSpace(branch),
		BaseSHA:   strings.TrimSpace(baseSHA),
		RepoRoot:  filepath.Clean(repoRoot),
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if marker.JobID == "" || marker.Branch == "" {
		return errors.New("worktree marker needs a job and a branch")
	}
	data, err := json.Marshal(marker)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(gitdir, ".pandorx-job-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, filepath.Join(gitdir, worktreeMarkerName))
}

// readWorktreeMarker reads the marker of a worktree. A missing, unreadable or
// unknown-schema marker is reported as absent: evidence must be exact.
func readWorktreeMarker(dir string) (worktreeMarker, bool) {
	gitdir, ok := worktreeGitdir(dir)
	if !ok {
		return worktreeMarker{}, false
	}
	data, err := os.ReadFile(filepath.Join(gitdir, worktreeMarkerName))
	if err != nil {
		return worktreeMarker{}, false
	}
	var marker worktreeMarker
	if err := json.Unmarshal(data, &marker); err != nil {
		return worktreeMarker{}, false
	}
	if marker.Schema != worktreeMarkerSchema || marker.JobID == "" || marker.Branch == "" {
		return worktreeMarker{}, false
	}
	return marker, true
}

// registeredWorktree is one entry of `git worktree list --porcelain`.
type registeredWorktree struct {
	Path     string
	HEAD     string
	Branch   string
	Detached bool
	Locked   bool
	Prunable bool
}

// registeredWorktrees lists the worktrees the repository knows about.
func (m *WorktreeManager) registeredWorktrees(ctx context.Context, root string) ([]registeredWorktree, error) {
	out, err := m.run(ctx, root, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	var worktrees []registeredWorktree
	for _, record := range strings.Split(string(out), "\x00\x00") {
		var entry registeredWorktree
		for _, field := range strings.Split(record, "\x00") {
			switch {
			case strings.HasPrefix(field, "worktree "):
				entry.Path = strings.TrimPrefix(field, "worktree ")
			case strings.HasPrefix(field, "HEAD "):
				entry.HEAD = strings.TrimPrefix(field, "HEAD ")
			case strings.HasPrefix(field, "branch "):
				entry.Branch = strings.TrimPrefix(strings.TrimPrefix(field, "branch "), "refs/heads/")
			case field == "detached":
				entry.Detached = true
			case field == "locked":
				entry.Locked = true
			case field == "prunable":
				entry.Prunable = true
			}
		}
		if entry.Path != "" {
			worktrees = append(worktrees, entry)
		}
	}
	return worktrees, nil
}

// pathWithin reports whether path is root or lives under it, after cleaning
// both. It is a lexical check on purpose: callers decide whether to follow
// symlinks, and the GC never does.
func pathWithin(root, path string) bool {
	root, path = filepath.Clean(root), filepath.Clean(path)
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// sanitizeWorktreeName turns a job id into a safe file and branch segment.
func sanitizeWorktreeName(id string) string {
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

// prefixWorktreeDirName ensures a worktree directory name begins with the
// owning project's slug while preserving the unique job suffix within 80 chars.
func prefixWorktreeDirName(projectPrefix, dirName, uniqueSuffix string) string {
	const maxLen = 80
	if projectPrefix == "" || strings.HasPrefix(strings.ToLower(dirName), strings.ToLower(projectPrefix)+"-") {
		return dirName
	}
	combined := projectPrefix + "-" + dirName
	if len(combined) <= maxLen {
		return combined
	}
	if uniqueSuffix != "" && len(projectPrefix)+1+len(uniqueSuffix) < maxLen {
		midBudget := maxLen - len(projectPrefix) - len(uniqueSuffix) - 2
		mid := strings.TrimSuffix(dirName, "-"+uniqueSuffix)
		if midBudget > 0 && len(mid) > midBudget {
			mid = strings.TrimRight(mid[:midBudget], "-.")
		}
		if mid != "" {
			return projectPrefix + "-" + mid + "-" + uniqueSuffix
		}
		return projectPrefix + "-" + uniqueSuffix
	}
	return strings.TrimRight(combined[:maxLen], "-.")
}

// Run executes git in dir and returns its standard output. It exposes the
// internal helper to consumers that drive a manager outside this package.
func (m *WorktreeManager) Run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return m.run(ctx, dir, args...)
}

// RevParse resolves revision in dir to a commit hash.
func (m *WorktreeManager) RevParse(ctx context.Context, dir, revision string) (string, error) {
	return m.revParse(ctx, dir, revision)
}
