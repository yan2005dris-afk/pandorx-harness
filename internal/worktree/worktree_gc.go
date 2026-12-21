package worktree

import (
	"bufio"
	"bytes"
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
	reasonNoBaseSHA         = "no_base_sha"
	reasonPersistFailed     = "persist_failed"
	reasonRemoveFailed      = "remove_failed"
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
	// LogJob appends one line to the Job log. It is optional so the worktree
	// context stays a leaf; the CLI wires it to jobs.AppendJobLog.
	LogJob func(jobID, line string) error
}

// TerminalGCOutcome is what the GC did (or would do) with one worktree.
type TerminalGCOutcome string

const (
	TerminalGCKept        TerminalGCOutcome = "kept"
	TerminalGCWouldRemove TerminalGCOutcome = "would_remove"
	TerminalGCRemoved     TerminalGCOutcome = "removed"
	TerminalGCFailed      TerminalGCOutcome = "failed"
)

// TerminalGCItem is the result for one registered worktree.
type TerminalGCItem struct {
	Dir     string
	JobID   string
	State   string
	Branch  string
	Patch   string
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
	Removed     int
	Failed      int
}

func (r *TerminalGCReport) add(item TerminalGCItem) {
	r.Items = append(r.Items, item)
	switch item.Outcome {
	case TerminalGCKept:
		r.Kept++
	case TerminalGCWouldRemove:
		r.WouldRemove++
	case TerminalGCRemoved:
		r.Removed++
	case TerminalGCFailed:
		r.Failed++
	}
}

// CollectTerminalWorktrees reports (and, once the removal is available,
// removes) worktrees of Jobs that are terminal, older than OlderThan and
// mapped by durable evidence. It never touches a worktree of a live Job, a
// ticket worktree, the main worktree, a symlink or a worktree without evidence
// of its Job.
// CollectTerminalWorktrees removes (or, with DryRun, reports) worktrees of Jobs
// that are terminal, older than OlderThan and mapped by durable evidence. It
// never touches a worktree of a live Job, a ticket worktree, the main worktree,
// a symlink or a worktree without evidence of its Job. Before removing one it
// persists the patch and the branch; a failed persistence keeps the worktree.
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
		jobID, baseSHA, evidenceReason := resolveJobEvidence(entry, root, legacy)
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
		if opts.DryRun {
			item.Outcome = TerminalGCWouldRemove
			report.add(item)
			continue
		}
		patch, removed, gcReason, gcErr := persistAndRemoveWorktree(ctx, manager, root, entry, jobID, baseSHA, snapshot.State)
		item.Patch = patch
		switch {
		case gcErr != nil:
			item.Outcome, item.Reason, item.Err = TerminalGCFailed, gcReason, gcErr
			report.add(item)
			failures = append(failures, fmt.Errorf("collect worktree of job %q: %w", jobID, gcErr))
		case !removed:
			// Another GC removed it first: idempotent, not a second winner.
			item.Outcome, item.Reason = TerminalGCKept, reasonNotRegistered
			report.add(item)
		default:
			item.Outcome = TerminalGCRemoved
			report.add(item)
			if opts.LogJob != nil {
				_ = opts.LogJob(jobID, fmt.Sprintf("job=%s worktree_state=gc_removed branch=%s patch=%s worktree=%s", jobID, entry.Branch, patch, entry.Path))
			}
		}
	}
	return report, errors.Join(failures...)
}

// persistAndRemoveWorktree persists the evidence and removes the worktree,
// retrying the transient git index lock a concurrent GC holds. When the
// directory disappears mid-flight the other GC won: it is reported as
// removed=false without an error.
func persistAndRemoveWorktree(ctx context.Context, manager *WorktreeManager, repoRoot string, entry registeredWorktree, jobID, baseSHA, state string) (string, bool, string, error) {
	var patch string
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		patch, err = persistWorktreeEvidence(ctx, manager, repoRoot, entry.Path, entry.Branch, jobID, baseSHA)
		if err != nil {
			if _, statErr := os.Lstat(entry.Path); errors.Is(statErr, os.ErrNotExist) {
				return patch, false, "", nil
			}
			if isGitLockError(err) && attempt < 2 {
				time.Sleep(time.Duration(attempt+1) * 20 * time.Millisecond)
				continue
			}
			return patch, false, reasonPersistFailed, err
		}
		if err := appendGCLog(repoRoot, fmt.Sprintf("remove job=%s state=%s branch=%q patch=%q worktree=%q", jobID, state, entry.Branch, patch, entry.Path)); err != nil {
			return patch, false, reasonPersistFailed, err
		}
		removed, err := removeRegisteredWorktree(ctx, manager, repoRoot, entry.Path)
		if err != nil {
			_ = appendGCLog(repoRoot, fmt.Sprintf("remove_failed job=%s worktree=%q error=%q", jobID, entry.Path, err))
			return patch, false, reasonRemoveFailed, err
		}
		if removed {
			_ = appendGCLog(repoRoot, fmt.Sprintf("removed job=%s state=%s branch=%q patch=%q worktree=%q", jobID, state, entry.Branch, patch, entry.Path))
		}
		return patch, removed, "", nil
	}
	return patch, false, reasonPersistFailed, err
}

// isGitLockError reports the transient lock contention a concurrent git
// process (another GC, a worker) produces.
func isGitLockError(err error) bool {
	message := strings.ToLower(err.Error())
	for _, token := range []string{"index.lock", "another git process", "cannot lock", "could not lock"} {
		if strings.Contains(message, token) {
			return true
		}
	}
	return false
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

// persistWorktreeEvidence writes the complete diff and the branch of a
// worktree before it is removed. It does not commit: a terminal Job's branch
// may already be published and the GC must not add commits to it.
func persistWorktreeEvidence(ctx context.Context, manager *WorktreeManager, repoRoot, dir, branch, jobID, baseSHA string) (string, error) {
	if _, err := manager.run(ctx, dir, append([]string{"add", "-A"}, stagePaths()...)...); err != nil {
		return "", fmt.Errorf("stage the work of job %q: %w", jobID, err)
	}
	base, err := patchBase(ctx, manager, repoRoot, dir, baseSHA)
	if err != nil {
		return "", err
	}
	patch, err := manager.run(ctx, dir, "diff", "--binary", base)
	if err != nil {
		return "", fmt.Errorf("read the diff of job %q: %w", jobID, err)
	}
	evidenceDir := filepath.Join(repoRoot, ".pandorx", "worktrees")
	if err := os.MkdirAll(evidenceDir, 0o755); err != nil {
		return "", fmt.Errorf("create the worktree evidence directory: %w", err)
	}
	name := sanitizeWorktreeName(jobID)
	patchPath, err := writePatchEvidence(evidenceDir, name, patch, time.Now())
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(evidenceDir, name+".branch"), []byte(branch+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("write the branch of job %q: %w", jobID, err)
	}
	return patchPath, nil
}

// patchBase resolves the commit the patch is taken against: the marker base
// when it is a real ancestor, else the merge base with the main worktree.
func patchBase(ctx context.Context, manager *WorktreeManager, repoRoot, dir, baseSHA string) (string, error) {
	if baseSHA != "" {
		if _, err := manager.revParse(ctx, dir, baseSHA+"^{commit}"); err == nil {
			if _, err := manager.run(ctx, dir, "merge-base", "--is-ancestor", baseSHA, "HEAD"); err == nil {
				return baseSHA, nil
			}
		}
	}
	mainHEAD, err := manager.revParse(ctx, repoRoot, "HEAD")
	if err != nil {
		return "", fmt.Errorf("%s: resolve the main HEAD: %w", reasonNoBaseSHA, err)
	}
	out, err := manager.run(ctx, dir, "merge-base", "HEAD", mainHEAD)
	if err != nil {
		return "", fmt.Errorf("%s: %w", reasonNoBaseSHA, err)
	}
	base := strings.TrimSpace(string(out))
	if base == "" {
		return "", errors.New(reasonNoBaseSHA)
	}
	return base, nil
}

// writePatchEvidence stores patch without ever overwriting a different
// previous patch: a differing one gets a timestamped suffix.
func writePatchEvidence(dir, name string, patch []byte, now time.Time) (string, error) {
	if len(patch) == 0 {
		return "", nil
	}
	target := filepath.Join(dir, name+".patch")
	if existing, err := os.ReadFile(target); err == nil {
		if bytes.Equal(existing, patch) {
			return target, nil
		}
		stem := fmt.Sprintf("%s.%d", name, now.UnixNano())
		target = filepath.Join(dir, stem+".patch")
		for i := 0; ; i++ {
			if _, err := os.Stat(target); errors.Is(err, os.ErrNotExist) {
				break
			}
			target = filepath.Join(dir, fmt.Sprintf("%s-%d.patch", stem, i))
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read the previous patch: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".patch-*.tmp")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(patch); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return "", err
	}
	return target, nil
}

// appendGCLog records one line in the project's worktree GC log.
func appendGCLog(repoRoot, line string) error {
	dir := filepath.Join(repoRoot, ".pandorx", "worktrees")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "gc.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = fmt.Fprintf(f, "%s %s\n", time.Now().UTC().Format(time.RFC3339), line)
	return err
}

// removeRegisteredWorktree removes a worktree and prunes its metadata. It
// reports whether this call removed it: losing the race with another GC is
// success when the directory is already gone, with removed=false.
func removeRegisteredWorktree(ctx context.Context, manager *WorktreeManager, repoRoot, dir string) (bool, error) {
	removed := false
	var removeErr error
	for attempt := 0; attempt < 3; attempt++ {
		if _, removeErr = manager.run(ctx, repoRoot, "worktree", "remove", "--force", dir); removeErr == nil {
			removed = true
			break
		}
		if _, statErr := os.Lstat(dir); errors.Is(statErr, os.ErrNotExist) {
			removeErr = nil
			break
		}
		time.Sleep(time.Duration(attempt+1) * 20 * time.Millisecond)
	}
	if removeErr != nil {
		return false, fmt.Errorf("git worktree remove %s: %w", dir, removeErr)
	}
	var pruneErr error
	for attempt := 0; attempt < 3; attempt++ {
		if _, pruneErr = manager.run(ctx, repoRoot, "worktree", "prune"); pruneErr == nil {
			return removed, nil
		}
		time.Sleep(time.Duration(attempt+1) * 20 * time.Millisecond)
	}
	return removed, fmt.Errorf("git worktree prune %s: %w", repoRoot, pruneErr)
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
