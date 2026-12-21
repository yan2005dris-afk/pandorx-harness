// Package project resolves the local runtime locations of a Pandorx
// workspace for clients that cannot import internal packages, such as Studio.
// It is the public bridge over the canonical storage and IPC path rules.
package project

import (
	"fmt"
	"path/filepath"

	"github.com/yan2005dris-afk/pandorx/internal/ipc"
)

// Paths are the locations a broker and its clients share for one workspace.
type Paths struct {
	// Workspace is the absolute workspace directory.
	Workspace string
	// DBPath is the project database, resolved like the broker does and
	// honouring the PANDORX_DB override.
	DBPath string
	// SocketPath is the conventional broker socket, inside a private
	// runtime directory next to the database.
	SocketPath string
}

// RuntimeDir is the private directory that owns the socket. The broker
// requires it to exist with mode 0700 and the current user as owner.
func (p Paths) RuntimeDir() string { return filepath.Dir(p.SocketPath) }

// Resolve returns the shared locations of one workspace. The socket follows
// the database so clones, worktrees and workspaces sharing a project name get
// consistent endpoints without any extra configuration.
func Resolve(workspace string) (Paths, error) {
	if workspace == "" {
		return Paths{}, fmt.Errorf("resolve project paths: workspace is empty")
	}
	dir, err := filepath.Abs(workspace)
	if err != nil {
		return Paths{}, fmt.Errorf("resolve project paths: %w", err)
	}
	dbPath, err := ipc.EffectiveWorkerDBPath(dir)
	if err != nil {
		return Paths{}, err
	}
	return Paths{
		Workspace:  dir,
		DBPath:     dbPath,
		SocketPath: filepath.Join(filepath.Dir(dbPath), "run", "broker.sock"),
	}, nil
}
