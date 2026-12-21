package worktree

import (
	"io/fs"
	"os"
)

// WorkspaceFilesFS reads files from a workspace.
type WorkspaceFilesFS struct{}

func (WorkspaceFilesFS) Lstat(path string) (fs.FileInfo, error) {
	return os.Lstat(path)
}

func (WorkspaceFilesFS) ReadFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func (WorkspaceFilesFS) Stat(path string) (fs.FileInfo, error) {
	return os.Stat(path)
}

var _ WorkspaceFiles = WorkspaceFilesFS{}
