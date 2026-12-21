package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/worktree"
)

func runWorktreeGCCommand(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := newWorktreeCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestWorktreeGCTerminalDryRunThenApply(t *testing.T) {
	repo := initGitRepo(t)
	base := filepath.Join(t.TempDir(), "worktrees")
	t.Setenv("PANDORX_WORKTREE_DIR", base)
	t.Setenv("PANDORX_HOME", t.TempDir())
	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	t.Setenv("PANDORX_DB", dbPath)

	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	old := time.Now().UTC().Add(-48 * time.Hour)
	jobRepo := jobs.NewDelegateJobRepositorySQLite(db.DB)
	for _, job := range []*jobs.DelegateJob{
		{ID: "job-old", Role: "implementer", Provider: "mock", Model: "m", Task: "old failed", CreatedAt: old},
		{ID: "job-running", Role: "implementer", Provider: "mock", Model: "m", Task: "running", CreatedAt: old},
		{ID: "job-zero", Role: "implementer", Provider: "mock", Model: "m", Task: "no finished_at", CreatedAt: old},
	} {
		if err := jobRepo.Enqueue(ctx, job); err != nil {
			t.Fatalf("enqueue %s: %v", job.ID, err)
		}
	}
	for _, update := range []struct {
		id       string
		state    string
		finished any
		lease    any
	}{
		{"job-old", "failed", old, nil},
		{"job-running", "running", old, time.Now().Add(time.Hour)},
		{"job-zero", "failed", nil, nil},
	} {
		if _, err := db.ExecContext(ctx,
			`UPDATE delegation_jobs SET state = ?, finished_at = ?, lease_expires_at = ? WHERE id = ?`,
			update.state, update.finished, update.lease, update.id); err != nil {
			t.Fatalf("update %s: %v", update.id, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	mgr := worktree.NewWorktreeManager(repo)
	oldWT, err := mgr.Create(ctx, "job-old")
	if err != nil {
		t.Fatal(err)
	}
	runningWT, err := mgr.Create(ctx, "job-running")
	if err != nil {
		t.Fatal(err)
	}
	zeroWT, err := mgr.Create(ctx, "job-zero")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldWT.Dir, "leftover.txt"), []byte("work of the terminal job\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	dryOut, err := runWorktreeGCCommand(t, "gc", "--terminal", "--workspace", repo, "--older-than", "24h")
	if err != nil {
		t.Fatalf("dry run: %v (%s)", err, dryOut)
	}
	if !strings.Contains(dryOut, "would remove") || !strings.Contains(dryOut, oldWT.Dir) {
		t.Fatalf("dry run must name the old worktree: %s", dryOut)
	}
	for _, dir := range []string{oldWT.Dir, runningWT.Dir, zeroWT.Dir} {
		if _, err := os.Stat(dir); err != nil {
			t.Fatalf("dry run removed %s: %v", dir, err)
		}
	}
	for _, line := range strings.Split(dryOut, "\n") {
		if (strings.Contains(line, "job-running") || strings.Contains(line, "job-zero")) && !strings.Contains(line, "keep") {
			t.Fatalf("a non-eligible job must be kept: %s", line)
		}
	}

	applyOut, err := runWorktreeGCCommand(t, "gc", "--terminal", "--workspace", repo, "--older-than", "24h", "--apply")
	if err != nil {
		t.Fatalf("apply: %v (%s)", err, applyOut)
	}
	if !strings.Contains(applyOut, "removed") || !strings.Contains(applyOut, oldWT.Dir) {
		t.Fatalf("apply must report the removal: %s", applyOut)
	}
	if _, err := os.Stat(oldWT.Dir); !os.IsNotExist(err) {
		t.Fatalf("old worktree still present: %v", err)
	}
	for _, dir := range []string{runningWT.Dir, zeroWT.Dir} {
		if _, err := os.Stat(dir); err != nil {
			t.Fatalf("non-eligible worktree %s was removed: %v", dir, err)
		}
	}
	if out := runGit(t, repo, "branch", "--list", oldWT.Branch); !strings.Contains(out, oldWT.Branch) {
		t.Fatalf("branch %q must be kept, got %q", oldWT.Branch, out)
	}
	patches, err := filepath.Glob(filepath.Join(repo, ".pandorx", "worktrees", "job-old*.patch"))
	if err != nil || len(patches) == 0 {
		t.Fatalf("patch evidence missing: %v, %v", patches, err)
	}

	againOut, err := runWorktreeGCCommand(t, "gc", "--terminal", "--workspace", repo, "--older-than", "24h", "--apply")
	if err != nil {
		t.Fatalf("rerun: %v (%s)", err, againOut)
	}
	if strings.Contains(againOut, oldWT.Dir) {
		t.Fatalf("rerun must be a no-op for the removed worktree: %s", againOut)
	}
}

func TestWorktreeGCTerminalFlagValidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"apply needs terminal", []string{"gc", "--apply"}, "--apply requires --terminal"},
		{"dry run and apply", []string{"gc", "--terminal", "--dry-run", "--apply"}, "mutually exclusive"},
		{"negative age", []string{"gc", "--terminal", "--older-than", "-1h"}, "cannot be negative"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := runWorktreeGCCommand(t, tc.args...)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}
