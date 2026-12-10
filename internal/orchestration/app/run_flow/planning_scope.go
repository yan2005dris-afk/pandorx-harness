package run_flow

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/gates"
)

func verifyPlanningScope(ctx context.Context, workspace, baseSHA string, declared []string) error {
	if workspace == "" || baseSHA == "" {
		return fmt.Errorf("planning scope requires an isolated Git worktree with a known base")
	}
	var paths []string
	for _, args := range [][]string{
		{"diff", "--name-only", "-z", "--no-renames", baseSHA, "--"},
		{"ls-files", "--others", "--exclude-standard", "-z"},
	} {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = workspace
		out, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("inspect changed planning files: %w", err)
		}
		if len(out) > 0 {
			paths = append(paths, strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")...)
		}
	}
	if err := gates.VerifyFileBoundaries(declared, paths); err != nil {
		return &ErrScopeViolation{Cause: err}
	}
	return nil
}
