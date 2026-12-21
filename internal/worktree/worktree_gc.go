package worktree

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// CollectOrphanWorktrees removes the orphan worktrees directly under base: a
// directory whose .git file points at a gitdir that no longer exists, because
// the repository it was created from is gone. Nothing else is touched: a
// worktree whose repository exists is kept even when it is clean (its job may
// still be running), and a directory that is not a worktree is not ours to
// judge. With dryRun it only reports what it would remove. A missing base is
// not an error.
func CollectOrphanWorktrees(base string, dryRun bool) ([]string, error) {
	entries, err := os.ReadDir(base)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("run_flow: read the worktrees directory: %w", err)
	}
	var removed []string
	var errs []error
	for _, entry := range entries {
		if !entry.IsDir() { // symlinks and files are never followed or removed
			continue
		}
		dir := filepath.Join(base, entry.Name())
		gitdir, ok := worktreeGitdir(dir)
		if !ok {
			continue
		}
		if _, err := os.Stat(gitdir); err == nil || !errors.Is(err, os.ErrNotExist) {
			continue // the repository still knows this worktree, or we cannot tell
		}
		if !dryRun {
			if err := os.RemoveAll(dir); err != nil {
				errs = append(errs, fmt.Errorf("remove orphan worktree %s: %w", dir, err))
				continue
			}
		}
		removed = append(removed, dir)
	}
	return removed, errors.Join(errs...)
}

// worktreeGitdir reads the gitdir a linked worktree's .git file points at.
func worktreeGitdir(dir string) (string, bool) {
	f, err := os.Open(filepath.Join(dir, ".git"))
	if err != nil {
		return "", false
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return "", false // a .git directory is a full repository, not a linked worktree
	}
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return "", false
	}
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "gitdir: ")
	if !ok || gitdir == "" {
		return "", false
	}
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(dir, gitdir)
	}
	return gitdir, true
}

// WorktreeBaseDir is the directory where job worktrees are created.
func WorktreeBaseDir() string { return defaultWorktreeBaseDir() }

// Keep reasons reported by the terminal GC. They are stable text because the
// CLI prints them and the operator reads them.
const (
	reasonOutsideBaseDir    = "outside_base_dir"
	reasonSymlink           = "symlink"
	reasonNotRegistered     = "not_registered"
	reasonNoJobEvidence     = "no_job_evidence"
	reasonAmbiguousEvidence = "ambiguous_evidence"
	reasonJobUnknown        = "job_unknown"
	reasonJobNotTerminal    = "job_not_terminal"
	reasonNoFinishedAt      = "no_finished_at"
	reasonTooRecent         = "too_recent"
	reasonLeaseAlive        = "lease_alive"
	reasonApplyUnavailable  = "apply_unavailable"
)

// JobSnapshot is the durable Job state the terminal GC needs. Terminal is
// decided by the caller with jobs.DelegateJobState.Terminal(), so the worktree
// context never duplicates the Job state machine.
type JobSnapshot struct {
	ID         string
	State      string
	Terminal   bool
	FinishedAt time.Time
	LeaseAlive bool
}

// JobLookup returns the snapshot of a Job, or found=false when the Job is
// unknown to the workspace.
type JobLookup func(ctx context.Context, jobID string) (snapshot JobSnapshot, found bool, err error)

// TerminalGCOptions configures the collection of preserved worktrees whose Job
// already reached a terminal state.
type TerminalGCOptions struct {
	BaseDir   string
	RepoRoot  string
	OlderThan time.Duration
	DryRun    bool
	Now       time.Time
	Jobs      JobLookup
}

// TerminalGCOutcome is what the GC did (or would do) with one worktree.
type TerminalGCOutcome string

const (
	TerminalGCKept        TerminalGCOutcome = "kept"
	TerminalGCWouldRemove TerminalGCOutcome = "would_remove"
	TerminalGCFailed      TerminalGCOutcome = "failed"
)

// TerminalGCItem is the result for one registered worktree.
type TerminalGCItem struct {
	Dir     string
	JobID   string
	State   string
	Branch  string
	Age     time.Duration
	Outcome TerminalGCOutcome
	Reason  string
	Err     error
}

// TerminalGCReport aggregates one run.
type TerminalGCReport struct {
	BaseDir     string
	Items       []TerminalGCItem
	Kept        int
	WouldRemove int
	Failed      int
}

func (r *TerminalGCReport) add(item TerminalGCItem) {
	r.Items = append(r.Items, item)
	switch item.Outcome {
	case TerminalGCKept:
		r.Kept++
	case TerminalGCWouldRemove:
		r.WouldRemove++
	case TerminalGCFailed:
		r.Failed++
	}
}

// CollectTerminalWorktrees reports (and, once the removal is available,
// removes) worktrees of Jobs that are terminal, older than OlderThan and
// mapped by durable evidence. It never touches a worktree of a live Job, a
// ticket worktree, the main worktree, a symlink or a worktree without evidence
// of its Job.
func CollectTerminalWorktrees(ctx context.Context, opts TerminalGCOptions) (TerminalGCReport, error) {
	report := TerminalGCReport{BaseDir: opts.BaseDir}
	if opts.Jobs == nil {
		return report, errors.New("worktree gc: a job lookup is required")
	}
	if opts.OlderThan < 0 {
		return report, errors.New("worktree gc: older-than cannot be negative")
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	base, err := filepath.Abs(opts.BaseDir)
	if err != nil {
		return report, fmt.Errorf("worktree gc: resolve the worktree base: %w", err)
	}
	repo, err := filepath.Abs(opts.RepoRoot)
	if err != nil {
		return report, fmt.Errorf("worktree gc: resolve the workspace: %w", err)
	}
	manager := NewWorktreeManager(repo)
	root, err := manager.repoRoot(ctx)
	if err != nil {
		return report, fmt.Errorf("worktree gc: %w", err)
	}
	registered, err := manager.registeredWorktrees(ctx, root)
	if err != nil {
		return report, fmt.Errorf("worktree gc: list worktrees: %w", err)
	}
	legacy := legacyBranchEvidence(root)
	var failures []error
	for i, entry := range registered {
		if i == 0 || samePath(entry.Path, root) {
			continue // the main worktree is never ours
		}
		if !pathWithin(base, entry.Path) {
			continue // not in the managed tree at all
		}
		item := TerminalGCItem{Dir: entry.Path, Branch: entry.Branch}
		rel, relErr := filepath.Rel(base, entry.Path)
		if relErr != nil || rel == "." || strings.ContainsRune(rel, filepath.Separator) {
			// Ticket worktrees live one level deeper; they are durable.
			item.Outcome, item.Reason = TerminalGCKept, reasonOutsideBaseDir
			report.add(item)
			continue
		}
		info, statErr := os.Lstat(entry.Path)
		switch {
		case statErr != nil:
			item.Outcome, item.Reason = TerminalGCKept, reasonNotRegistered
			report.add(item)
			continue
		case info.Mode()&os.ModeSymlink != 0:
			item.Outcome, item.Reason = TerminalGCKept, reasonSymlink
			report.add(item)
			continue
		case !info.IsDir():
			item.Outcome, item.Reason = TerminalGCKept, reasonNotRegistered
			report.add(item)
			continue
		}
		jobID, _, evidenceReason := resolveJobEvidence(entry, root, legacy)
		if evidenceReason != "" {
			item.Outcome, item.Reason = TerminalGCKept, evidenceReason
			report.add(item)
			continue
		}
		item.JobID = jobID
		snapshot, found, lookupErr := opts.Jobs(ctx, jobID)
		if lookupErr != nil {
			item.Outcome, item.Reason, item.Err = TerminalGCFailed, reasonJobUnknown, lookupErr
			report.add(item)
			failures = append(failures, fmt.Errorf("read job %q: %w", jobID, lookupErr))
			continue
		}
		if !found {
			item.Outcome, item.Reason = TerminalGCKept, reasonJobUnknown
			report.add(item)
			continue
		}
		item.State = snapshot.State
		switch {
		case !snapshot.Terminal:
			item.Outcome, item.Reason = TerminalGCKept, reasonJobNotTerminal
		case snapshot.LeaseAlive:
			item.Outcome, item.Reason = TerminalGCKept, reasonLeaseAlive
		case snapshot.FinishedAt.IsZero():
			item.Outcome, item.Reason = TerminalGCKept, reasonNoFinishedAt
		default:
			item.Age = now.Sub(snapshot.FinishedAt)
			if item.Age < opts.OlderThan {
				item.Outcome, item.Reason = TerminalGCKept, reasonTooRecent
			}
		}
		if item.Outcome == TerminalGCKept {
			report.add(item)
			continue
		}
		if !opts.DryRun {
			err := errors.New("worktree gc: removing a worktree is not available yet")
			item.Outcome, item.Reason, item.Err = TerminalGCFailed, reasonApplyUnavailable, err
			report.add(item)
			failures = append(failures, err)
			continue
		}
		item.Outcome = TerminalGCWouldRemove
		report.add(item)
	}
	return report, errors.Join(failures...)
}

// resolveJobEvidence maps a registered worktree to exactly one Job using the
// marker first and the legacy .branch files as a compatibility fallback. Any
// contradiction or ambiguity keeps the worktree.
func resolveJobEvidence(entry registeredWorktree, repoRoot string, legacy map[string][]string) (jobID, baseSHA, reason string) {
	marker, hasMarker := readWorktreeMarker(entry.Path)
	if hasMarker {
		if entry.Branch == "" || marker.Branch != entry.Branch {
			return "", "", reasonAmbiguousEvidence
		}
		if marker.RepoRoot != "" && !samePath(marker.RepoRoot, repoRoot) {
			return "", "", reasonAmbiguousEvidence
		}
	}
	legacyJobs := legacy[entry.Branch]
	if hasMarker {
		switch {
		case len(legacyJobs) > 1:
			return "", "", reasonAmbiguousEvidence
		case len(legacyJobs) == 1 && legacyJobs[0] != marker.JobID:
			return "", "", reasonAmbiguousEvidence
		}
		return marker.JobID, marker.BaseSHA, ""
	}
	switch len(legacyJobs) {
	case 0:
		return "", "", reasonNoJobEvidence
	case 1:
		return legacyJobs[0], "", ""
	default:
		return "", "", reasonAmbiguousEvidence
	}
}

// legacyBranchEvidence builds branch -> Job from the .branch files that
// persist writes next to the worktrees. The file name is the sanitized Job id.
func legacyBranchEvidence(repoRoot string) map[string][]string {
	evidence := map[string][]string{}
	dir := filepath.Join(repoRoot, ".pandorx", "worktrees")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return evidence
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".branch") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		branch := strings.TrimSpace(string(data))
		if branch == "" {
			continue
		}
		jobID := strings.TrimSuffix(entry.Name(), ".branch")
		evidence[branch] = append(evidence[branch], jobID)
	}
	return evidence
}

// samePath compares two paths lexically after making them absolute.
func samePath(a, b string) bool {
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return filepath.Clean(aa) == filepath.Clean(bb)
}
