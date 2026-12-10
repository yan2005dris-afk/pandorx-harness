// Package git provides the filesystem + git adapter for the pdd_doctor port.
package git

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	pdd_doctor "github.com/yan2005dris-afk/pandorx/internal/pdd/app/pdd_doctor"
)

// MaxFileBytes is the largest pdd item the adapter will read. Larger files are
// refused with ErrFileTooLarge so one oversized file cannot stall a run.
const MaxFileBytes = 1 << 20

// ErrFileTooLarge is returned by ReadFile for files above MaxFileBytes.
var ErrFileTooLarge = errors.New("file exceeds the pdd_doctor size limit")

// WorkspaceReaderGit implements the pdd_doctor.Reader port using os/exec
// for git commands and os for filesystem operations.
type WorkspaceReaderGit struct {
	RootDir string
}

// Compile-time assertion that WorkspaceReaderGit satisfies the Reader port.
var _ pdd_doctor.Reader = (*WorkspaceReaderGit)(nil)

// NewWorkspaceReaderGit creates a reader rooted at rootDir.
func NewWorkspaceReaderGit(rootDir string) *WorkspaceReaderGit {
	if rootDir == "" {
		rootDir = "."
	}
	return &WorkspaceReaderGit{RootDir: rootDir}
}

func (r *WorkspaceReaderGit) runGit(args ...string) ([]byte, error) {
	// Every git call, including the --fix mutations, is pinned to RootDir with
	// -C so the repository inspected is always the repository modified.
	cmd := exec.Command("git", append([]string{"-C", r.RootDir}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return nil, &GitError{Cmd: args, Err: err, Stderr: stderr.String()}
	}
	return stdout.Bytes(), nil
}

// GitError carries context about a failed git command.
type GitError struct {
	Cmd    []string
	Err    error
	Stderr string
}

func (e *GitError) Error() string {
	return "git " + strings.Join(e.Cmd, " ") + ": " + e.Err.Error() + ": " + e.Stderr
}

func (e *GitError) Unwrap() error {
	return e.Err
}

// ListActiveItems returns markdown files in pdd/active/.
func (r *WorkspaceReaderGit) ListActiveItems() ([]string, error) {
	return r.listDir("pdd/active")
}

// ListPlanItems returns markdown files in pdd/plan/.
func (r *WorkspaceReaderGit) ListPlanItems() ([]string, error) {
	return r.listDir("pdd/plan")
}

// ListProgressItems returns markdown files in pdd/progress/.
func (r *WorkspaceReaderGit) ListProgressItems() ([]string, error) {
	return r.listDir("pdd/progress")
}

// ListReviewItems returns markdown files in pdd/review/.
func (r *WorkspaceReaderGit) ListReviewItems() ([]string, error) {
	return r.listDir("pdd/review")
}

// ListArchiveItems returns markdown files in pdd/archive/.
func (r *WorkspaceReaderGit) ListArchiveItems() ([]string, error) {
	return r.listDir("pdd/archive")
}

func (r *WorkspaceReaderGit) listDir(relDir string) ([]string, error) {
	absDir := filepath.Join(r.RootDir, relDir)
	entries, err := os.ReadDir(absDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			files = append(files, relDir+"/"+e.Name())
		}
	}
	return files, nil
}

// ReadFile returns the content of a file at the given relative path.
func (r *WorkspaceReaderGit) ReadFile(path string) ([]byte, error) {
	full := filepath.Join(r.RootDir, path)
	info, err := os.Stat(full)
	if err != nil {
		return nil, err
	}
	if info.Size() > MaxFileBytes {
		return nil, ErrFileTooLarge
	}
	return os.ReadFile(full)
}

// MergedBranches returns branch names merged into develop.
func (r *WorkspaceReaderGit) MergedBranches() ([]string, error) {
	out, err := r.runGit("branch", "--merged", "develop")
	if err != nil {
		return nil, err
	}
	var branches []string
	for _, line := range strings.Split(string(out), "\n") {
		branch := strings.TrimSpace(line)
		// Strip leading "* " or "  "
		branch = strings.TrimPrefix(branch, "* ")
		branch = strings.TrimSpace(branch)
		if branch != "" && branch != "develop" {
			branches = append(branches, branch)
		}
	}
	return branches, nil
}

// SlugInDevelopCommits checks whether the slug appears in any commit message on develop.
func (r *WorkspaceReaderGit) SlugInDevelopCommits(slug string) (bool, error) {
	out, err := r.runGit("log", "--oneline", "develop")
	if err != nil {
		return false, err
	}
	return strings.Contains(string(out), slug), nil
}

// FileMode returns the fs.FileMode for a path.
func (r *WorkspaceReaderGit) FileMode(path string) (fs.FileMode, error) {
	info, err := os.Stat(filepath.Join(r.RootDir, path))
	if err != nil {
		return 0, err
	}
	return info.Mode(), nil
}

// Rename moves a file using git mv.
func (r *WorkspaceReaderGit) Rename(src, dst string) error {
	_, err := r.runGit("mv", src, dst)
	return err
}

// Remove deletes a file using git rm.
func (r *WorkspaceReaderGit) Remove(path string) error {
	_, err := r.runGit("rm", path)
	return err
}

// UpdateStatus updates the Status field of a PDD work-item document.
func (r *WorkspaceReaderGit) UpdateStatus(path, status string) error {
	return UpdateStatusFile(filepath.Join(r.RootDir, path), status)
}
