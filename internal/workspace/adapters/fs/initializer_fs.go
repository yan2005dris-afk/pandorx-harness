package fs

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/yan2005dris-afk/pandorx/internal/workspace/app"
)

var _ app.Initializer = (*InitializerFS)(nil)

// InitializerFS creates the hidden metadata directory used by a workspace.
type InitializerFS struct{}

// NewInitializerFS returns an InitializerFS.
func NewInitializerFS() *InitializerFS { return &InitializerFS{} }

// Initialize creates the .pandorx/ directory inside dir, idempotently.
func (i *InitializerFS) Initialize(dir string) error {
	if dir == "" {
		return fmt.Errorf("workspace directory is required")
	}
	if err := os.MkdirAll(filepath.Join(dir, ".pandorx"), 0o700); err != nil {
		return fmt.Errorf("create .pandorx directory: %w", err)
	}
	return nil
}
