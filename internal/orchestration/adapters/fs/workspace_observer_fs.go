package fs

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

var _ run_flow.WorkspaceObserver = WorkspaceObserverFS{}

// ignoredDirs hold what the harness itself writes (tickets, outputs) and the
// version-control internals: neither is work of the agent.
var ignoredDirs = map[string]bool{".pandorx": true, ".git": true}

// WorkspaceObserverFS observes a directory tree as one line per file (path,
// size and modification time), sorted. Equal observations mean no change.
type WorkspaceObserverFS struct{}

// Observe returns the fingerprint of the tree rooted at dir.
func (WorkspaceObserverFS) Observe(dir string) (string, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("observe workspace: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("observe workspace: %q is not a directory", dir)
	}
	var lines []string
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != dir && ignoredDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		lines = append(lines, fmt.Sprintf("%s|%d|%d", rel, fi.Size(), fi.ModTime().UnixNano()))
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("observe workspace: %w", err)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n"), nil
}
