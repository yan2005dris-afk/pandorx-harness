package verifier

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

const DefaultMaxDiffBudget = 400

type DiffBudgetExceededError struct {
	ChangedLines int
	MaxBudget    int
}

func (e *DiffBudgetExceededError) Error() string {
	return fmt.Sprintf("diff budget gate: authored changed lines (%d) exceed maximum budget (%d lines) without declared stacked PR / chained PR decomposition",
		e.ChangedLines, e.MaxBudget)
}

func VerifyDiffBudget(changedLines int, maxBudget int, hasStackedStrategy bool) error {
	if maxBudget <= 0 {
		maxBudget = DefaultMaxDiffBudget
	}
	if hasStackedStrategy {
		return nil
	}
	if changedLines > maxBudget {
		return &DiffBudgetExceededError{
			ChangedLines: changedLines,
			MaxBudget:    maxBudget,
		}
	}
	return nil
}

// AuthoredChangedLines returns the number of lines the human authored in the
// workspace: tracked changes from `git diff --numstat` (added+deleted, binary
// entries marked "-" ignored) plus the added line count of untracked files
// listed by `git status --porcelain`. It never derives the count from LLM
// text.
func AuthoredChangedLines(ctx context.Context, workspaceDir string) (int, error) {
	if workspaceDir == "" {
		workspaceDir = "."
	}
	total := 0

	// Tracked changes: working tree vs index.
	if out, err := runGitForGates(ctx, workspaceDir, "diff", "--numstat"); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 3 {
				continue
			}
			if fields[0] == "-" || fields[1] == "-" {
				continue // binary entry
			}
			// Pandorx artifacts (plan/apply/work items) are harness output,
			// not human-authored change: ignore them for the budget.
			if isIgnoredScopeFile(fields[2]) {
				continue
			}
			added, err1 := strconv.Atoi(fields[0])
			deleted, err2 := strconv.Atoi(fields[1])
			if err1 != nil || err2 != nil {
				continue
			}
			total += added + deleted
		}
	}

	// Untracked files: count the added lines of each one. `git status
	// --porcelain` may report an untracked directory as a single `?? dir/`
	// entry, so walk directories to reach the files inside. Each walked file
	// is checked against isIgnoredScopeFile so pandorx artifacts under an
	// reported directory (e.g. `?? pdd/`) are not counted.
	if out, err := runGitForGates(ctx, workspaceDir, "status", "--porcelain=v1"); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			trimmed := strings.TrimSpace(line)
			if len(trimmed) < 3 || !strings.HasPrefix(trimmed, "??") {
				continue
			}
			path := strings.TrimSpace(trimmed[2:])
			if arrow := strings.Index(path, "->"); arrow != -1 {
				path = strings.TrimSpace(path[arrow+2:])
			}
			full := filepath.Join(workspaceDir, path)
			if err := countPathLines(workspaceDir, full, &total); err != nil {
				continue
			}
		}
	}

	return total, nil
}

func countPathLines(workspaceDir, path string, total *int) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return filepath.Walk(path, func(wp string, fi os.FileInfo, err error) error {
			if err != nil || fi.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(workspaceDir, wp)
			if err != nil {
				return nil
			}
			if isIgnoredScopeFile(rel) {
				return nil
			}
			n, err := countLines(wp)
			if err != nil {
				return nil
			}
			*total += n
			return nil
		})
	}
	rel, err := filepath.Rel(workspaceDir, path)
	if err != nil {
		return nil
	}
	if isIgnoredScopeFile(rel) {
		return nil
	}
	n, err := countLines(path)
	if err != nil {
		return err
	}
	*total += n
	return nil
}

func runGitForGates(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	return cmd.Output()
}

func countLines(path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	if len(data) == 0 {
		return 0, nil
	}
	n := strings.Count(string(data), "\n")
	if !strings.HasSuffix(string(data), "\n") {
		n++
	}
	return n, nil
}

// StackedStrategyFromPlan reports whether the plan's Section 1 declares a
// stacked PR / work-unit delivery strategy. It reuses isStackedDelivery on
// the Estrategia de entrega line parsed by ParseTaskSizing.
func StackedStrategyFromPlan(planContent string) bool {
	sizing := orchestration.ParseTaskSizing(planContent)
	return orchestration.IsStackedDelivery(sizing.DeliveryStrategy)
}
