package capabilities

import (
	"context"
)

// CommandRunner is the port for executing external commands.
//
// It is injectable so tests can stub command execution and remain hermetic:
// no real npm, npx, or binary invocations happen in unit tests.
type CommandRunner interface {
	// Run executes name with the given args. It must return an error when
	// the command fails or cannot be started.
	Run(ctx context.Context, name string, args ...string) error
}

// Status is the installation status of a provisionable tool.
type Status string

const (
	// StatusInstalled means the tool's binary is present on PATH (or the
	// skill's body file exists on disk).
	StatusInstalled Status = "installed"

	// StatusMissing means the tool is not present and can be installed
	// through its declared install command.
	StatusMissing Status = "missing"

	// StatusRemote means the tool is a remote endpoint (e.g. an HTTP MCP
	// server) that requires no local binary or installation.
	StatusRemote Status = "remote"
)

// ToolStatus reports the installation status of a single tool.
type ToolStatus struct {
	// ID is the capability id (MCP server id or skill id).
	ID string
	// Kind is "mcp_server" or "skill".
	Kind string
	// Status is one of StatusInstalled, StatusMissing, or StatusRemote.
	Status Status
	// Binary is the executable name on PATH for stdio MCP servers.
	Binary string
	// InstallCommand is the command used to install the tool when missing.
	InstallCommand string
	// Dependencies are the runtime tools required to run the install
	// command (e.g. "npm", "go"). Empty when no external dependency is
	// needed.
	Dependencies []string
}
