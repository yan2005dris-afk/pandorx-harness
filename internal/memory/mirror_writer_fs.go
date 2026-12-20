package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// MirrorPath is the human readable mirror of the project memory, the
	// file ADR 0007 requires.
	MirrorPath = ".pandorx/MEMORIES.md"

	// AgentsPath is the file the project instructions live in.
	AgentsPath = "AGENTS.md"

	// ManagedBlockStart and ManagedBlockEnd delimit the part of AGENTS.md
	// that pandorx owns. Anything outside them belongs to the human.
	ManagedBlockStart = "<!-- pandorx:profile:start -->"
	ManagedBlockEnd   = "<!-- pandorx:profile:end -->"
)

// MirrorWriterFS writes the human readable mirrors of the project memory.
//
// The AGENTS.md of a project is a human file as much as a pandorx one, so
// the writer never overwrites it. It writes a managed block between two
// markers, and it refuses to touch a file that does not carry them.
type MirrorWriterFS struct{}

// WriteMemories writes the human readable mirror of the project memory.
func (w *MirrorWriterFS) WriteMemories(dir, content string) error {
	if dir == "" {
		return fmt.Errorf("mirror: directory is required")
	}
	path := filepath.Join(dir, filepath.FromSlash(MirrorPath))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("mirror: create %s: %w", filepath.Dir(path), err)
	}
	mode, err := existingMode(path)
	if err != nil {
		return fmt.Errorf("mirror: inspect %s: %w", path, err)
	}
	if err := writeAtomic(path, []byte(content), mode); err != nil {
		return fmt.Errorf("mirror: write %s: %w", path, err)
	}
	return nil
}

// WriteAgentsBlock writes the managed block of the project instructions.
//
// It reports whether it wrote. A file that exists without the markers is
// left exactly as it is: the instructions of a project belong to the human
// who owns the project, and pandorx does not overwrite what it does not
// own.
func (w *MirrorWriterFS) WriteAgentsBlock(dir, content string) (bool, error) {
	if dir == "" {
		return false, fmt.Errorf("mirror: directory is required")
	}
	path := filepath.Join(dir, AgentsPath)
	if _, err := os.Lstat(path); err == nil {
		if info, statErr := os.Lstat(path); statErr != nil {
			return false, fmt.Errorf("mirror: inspect %s: %w", path, statErr)
		} else if info.Mode()&os.ModeSymlink != 0 {
			return false, fmt.Errorf("mirror: refuse symlink %s", path)
		}
	}
	existing, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return false, fmt.Errorf("mirror: read %s: %w", path, err)
	}
	block := ManagedBlockStart + "\n" + strings.TrimRight(content, "\n") + "\n" + ManagedBlockEnd + "\n"

	if os.IsNotExist(err) {
		if err := writeAtomic(path, []byte(block), 0o600); err != nil {
			return false, fmt.Errorf("mirror: write %s: %w", path, err)
		}
		return true, nil
	}

	text := string(existing)
	start := strings.Index(text, ManagedBlockStart)
	end := strings.Index(text, ManagedBlockEnd)
	if start < 0 || end < 0 || end < start {
		return false, nil
	}
	suffixStart := end + len(ManagedBlockEnd)
	if suffixStart < len(text) && text[suffixStart] == '\r' {
		suffixStart++
	}
	if suffixStart < len(text) && text[suffixStart] == '\n' {
		suffixStart++
	}
	updated := text[:start] + block + text[suffixStart:]
	mode, err := existingMode(path)
	if err != nil {
		return false, fmt.Errorf("mirror: inspect %s: %w", path, err)
	}
	if err := writeAtomic(path, []byte(updated), mode); err != nil {
		return false, fmt.Errorf("mirror: write %s: %w", path, err)
	}
	return true, nil
}

func existingMode(path string) (os.FileMode, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return 0o600, nil
	}
	if err != nil {
		return 0, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return 0, fmt.Errorf("refuse symlink %s", path)
	}
	return info.Mode().Perm(), nil
}

func writeAtomic(path string, content []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".pandorx-mirror-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(content); err != nil {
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
	return os.Rename(tmpPath, path)
}
