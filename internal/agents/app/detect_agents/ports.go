package detect_agents

import (
	"context"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
)

// Environment is the port used to inspect the host machine.
type Environment interface {
	// HomeDir returns the current user's home directory.
	HomeDir() (string, error)
	// LookPath resolves a binary name against PATH.
	LookPath(binary string) (string, error)
	// PathExists reports whether a path exists.
	PathExists(path string) (bool, error)
	// IsDir reports whether a path is a directory.
	IsDir(path string) (bool, error)
	// FileVersion runs the resolved binary with --version and returns the
	// first line of its output.
	FileVersion(ctx context.Context, binaryPath string) (string, error)
	// Env returns the value of an environment variable, or an empty string
	// when it is unset.
	Env(name string) string
}

// ManifestReader reports which agents pandorx already manages.
type ManifestReader interface {
	// ManagedAgents returns the managed flag per agent id.
	ManagedAgents(ctx context.Context) (map[agents.AgentID]bool, error)
}
