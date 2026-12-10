package fs

import (
	"io/fs"
	"os"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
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

var _ delegate.WorkspaceFiles = WorkspaceFilesFS{}
