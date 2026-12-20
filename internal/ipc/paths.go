package ipc

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// EffectiveWorkerDBPath resolves the project database used by the IPC server,
// honouring the PANDORX_DB override and returning an absolute path.
func EffectiveWorkerDBPath(workspace string) (string, error) {
	if env := os.Getenv("PANDORX_DB"); env != "" {
		path, err := filepath.Abs(env)
		if err != nil {
			return "", fmt.Errorf("resolve project database path: %w", err)
		}
		return path, nil
	}
	path, err := storage.ProjectDBPath(workspace)
	if err != nil {
		return "", fmt.Errorf("resolve project database path: %w", err)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve project database path: %w", err)
	}
	return path, nil
}

func effectiveWorkerDBPath(workspace string) (string, error) {
	return EffectiveWorkerDBPath(workspace)
}
