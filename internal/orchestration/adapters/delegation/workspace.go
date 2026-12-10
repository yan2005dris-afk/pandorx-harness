package delegation

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// WorkspaceEnvVar is the environment variable that declares the workspace of
// the server.
//
// It is the equivalent of the --workspace flag: same meaning, same
// validation. The flag wins over it, because a flag is a decision of the
// person that launched the command and the variable is only the environment
// the command inherited.
const WorkspaceEnvVar = "PANDORX_WORKSPACE"

// WorkspaceSource says which layer declared the workspace.
type WorkspaceSource string

const (
	// WorkspaceSourceFlag is the --workspace flag.
	WorkspaceSourceFlag WorkspaceSource = "flag"

	// WorkspaceSourceEnv is the PANDORX_WORKSPACE variable.
	WorkspaceSourceEnv WorkspaceSource = "env"

	// WorkspaceSourceCwd is the working directory of the process.
	WorkspaceSourceCwd WorkspaceSource = "cwd"
)

// String returns the string representation of the source.
func (s WorkspaceSource) String() string { return string(s) }

// Workspace is the workspace the server works in.
//
// It is resolved once, before anything reads the catalog, and it does not
// change while the server runs: a tool that reads the catalog and a tool
// that materializes a ticket see the same workspace.
type Workspace struct {
	// Dir is the absolute path of the workspace, with the symlinks
	// evaluated. It is never empty: a server without a workspace has
	// nothing to work on.
	Dir string

	// Source says which layer declared it.
	Source WorkspaceSource
}

// ResolveWorkspace resolves the workspace of the server.
//
// The layers, from the strongest to the weakest:
//
//  1. the --workspace flag,
//  2. the PANDORX_WORKSPACE environment variable,
//  3. the working directory of the process.
//
// The first layer that declares something wins. An empty value means "not
// declared" and lets the next layer speak.
//
// A declared directory that does not exist, or that is not a directory, is an
// error and not a fall back to another layer: a person that declares a
// workspace does not get another one in silence.
func ResolveWorkspace(flagValue, envValue string) (Workspace, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return Workspace{}, fmt.Errorf("workspace: read the working directory: %w", err)
	}
	return resolveWorkspace(flagValue, envValue, cwd)
}

// resolveWorkspace is the resolution with the working directory given: the
// three layers are taken as they are and the winner is resolved.
func resolveWorkspace(flagValue, envValue, cwd string) (Workspace, error) {
	layers := []struct {
		source WorkspaceSource
		value  string
	}{
		{WorkspaceSourceFlag, flagValue},
		{WorkspaceSourceEnv, envValue},
		{WorkspaceSourceCwd, cwd},
	}

	for _, layer := range layers {
		declared := strings.TrimSpace(layer.value)
		if declared == "" {
			continue
		}
		dir, err := resolveWorkspaceDir(declared)
		if err != nil {
			return Workspace{}, err
		}
		return Workspace{Dir: dir, Source: layer.source}, nil
	}

	return Workspace{}, fmt.Errorf("workspace: no workspace was declared and the working directory is unknown")
}

// resolveWorkspaceDir resolves a declared directory to an absolute path with
// the symlinks evaluated, and refuses the ones that are not a workspace.
func resolveWorkspaceDir(declared string) (string, error) {
	abs, err := filepath.Abs(declared)
	if err != nil {
		return "", fmt.Errorf("workspace: %q is not a path: %w", declared, err)
	}

	evaled, err := filepath.EvalSymlinks(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("workspace: %q is not a directory", abs)
		}
		return "", fmt.Errorf("workspace: %q cannot be read: %w", abs, err)
	}

	info, err := os.Stat(evaled)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("workspace: %q is not a directory", abs)
		}
		return "", fmt.Errorf("workspace: %q cannot be read: %w", abs, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("workspace: %q is not a directory", abs)
	}

	// The system root is not a workspace: the workspace decides where the
	// ticket is materialized and which project policy is read.
	if filepath.Clean(evaled) == string(filepath.Separator) {
		return "", fmt.Errorf("workspace: %q is not a workspace: the system root is not one", evaled)
	}

	return evaled, nil
}
