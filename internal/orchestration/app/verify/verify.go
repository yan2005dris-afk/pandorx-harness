// Package verify resolves verification commands from active domain profiles.
//
// It replaces the hardcoded "go test ./... -count=1" in the report service
// with commands declared by the profile. For backend-go profiles the commands
// come directly from the profile YAML; for frontend profiles the commands are
// auto-detected from package.json scripts and the package manager lockfile.
package verify

import (
	"context"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// VerifyStep is one verification command to run, optionally scoped to a
// sub-directory (monorepo).
type VerifyStep struct {
	// Name is a human-readable label, e.g. "test", "lint".
	Name string

	// Command is the command to execute, e.g. "go test ./... -count=1" or
	// "npm run lint". It is split into args for safe exec (no shell).
	Command string

	// Args are the arguments to pass to the command. They are derived from
	// Command by splitting on whitespace; the first token is the program.
	Args []string

	// Dir is the sub-directory relative to the workspace root where the
	// command should run. Empty means the workspace root.
	Dir string
}

// Resolver resolves the effective verification steps given the active
// profiles and optionally a workspace inspection.
type Resolver interface {
	Resolve(ctx context.Context, profiles []orchestration.Profile, inspection *project.Inspection, workspaceDir string) ([]VerifyStep, error)
}
