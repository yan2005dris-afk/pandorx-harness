package inspect

import (
	"context"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// WorkspaceReader reads the deterministic facts of a workspace.
//
// The reader is the only part of the inspection that touches the machine. It
// answers "what is in this directory", never "what should the project be".
// The conclusion is the service's job, which keeps the mapping from facts
// to stages testable without a filesystem.
type WorkspaceReader interface {
	// Read inspects dir and returns the facts found. It must not fail
	// because the workspace is empty: a directory with nothing in it is
	// a greenfield workspace, not an error.
	Read(ctx context.Context, dir string) (*project.Inspection, error)
}
