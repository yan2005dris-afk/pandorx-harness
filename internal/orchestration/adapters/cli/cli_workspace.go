package cli

import (
	"fmt"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"os"
	"path/filepath"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// resolveWorkspace resolves the workspace of the machine.
//
// The flag wins over the environment, and the environment wins over the
// working directory of the process.
func resolveWorkspace(flagValue string) (orchdelegation.Workspace, error) {
	return orchdelegation.ResolveWorkspace(flagValue, os.Getenv(orchdelegation.WorkspaceEnvVar))
}

// resolveDBPath returns the path of the project database.
//
// The explicit --db wins, then the PANDORX_DB environment variable, and
// otherwise the base of the resolved workspace: a base belongs to the
// workspace it was opened for, and the centralized layout derives the
// identifier of the project from the workspace path.
func resolveDBPath(dbFlag, workspace string) (string, error) {
	if strings.TrimSpace(dbFlag) != "" {
		return dbFlag, nil
	}
	if env := strings.TrimSpace(os.Getenv("PANDORX_DB")); env != "" {
		return env, nil
	}
	path, err := storage.ProjectDBPath(workspace)
	if err != nil {
		return "", fmt.Errorf("the database of the workspace %q: %w", workspace, err)
	}
	return path, nil
}

// workspaceOf returns the workspace for a store path. For the centralized
// layout, whose path does not encode the project directory, it uses the CWD.
func workspaceOf(dbPath string) string {
	dir := filepath.Dir(dbPath)
	if filepath.Base(dir) == ".pandorx" {
		return filepath.Dir(dir)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "."
	}
	return cwd
}
