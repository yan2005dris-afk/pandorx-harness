package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ErrUnsafePath reports a path that is not confined to a store root:
// absolute, empty, carrying "..", naming the root itself, or reaching a
// symlink below it (ADR 0047 D7).
var ErrUnsafePath = errors.New("storage: unsafe path")

// LocalPath joins rel below root after proving rel cannot escape it: it must
// be relative, non-empty, name something other than the root, and carry no
// ".." component, even one that would normalize back inside.
func LocalPath(root, rel string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("%w: empty root", ErrUnsafePath)
	}
	if !filepath.IsLocal(rel) {
		return "", fmt.Errorf("%w: %q is not local", ErrUnsafePath, rel)
	}
	clean := filepath.Clean(rel)
	if clean == "." {
		return "", fmt.Errorf("%w: %q names the root", ErrUnsafePath, rel)
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == ".." {
			return "", fmt.Errorf("%w: %q carries a parent component", ErrUnsafePath, rel)
		}
	}
	return filepath.Join(root, clean), nil
}

// ConfinedPath returns root/rel after checking every existing component
// below root with Lstat: a symlink at any level is refused, even one that
// points back inside the root. A component that does not exist ends the walk;
// callers that open the path still get a typed not-found error.
func ConfinedPath(root, rel string) (string, error) {
	joined, err := LocalPath(root, rel)
	if err != nil {
		return "", err
	}
	current := root
	for _, part := range strings.Split(filepath.Clean(rel), string(filepath.Separator)) {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				break
			}
			return "", fmt.Errorf("storage: stat %q: %w", current, err)
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return "", fmt.Errorf("%w: %q is a symlink", ErrUnsafePath, current)
		}
	}
	return joined, nil
}

// OpenConfined opens root/rel for reading. ConfinedPath refuses symlinks that
// already exist and os.Root keeps the open confined to root if a component is
// swapped after the check.
func OpenConfined(root, rel string) (*os.File, error) {
	path, err := ConfinedPath(root, rel)
	if err != nil {
		return nil, err
	}
	rootFS, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("storage: open root %q: %w", root, err)
	}
	defer rootFS.Close()
	file, err := rootFS.Open(filepath.Clean(rel))
	if err != nil {
		return nil, fmt.Errorf("storage: open %q: %w", path, err)
	}
	return file, nil
}
