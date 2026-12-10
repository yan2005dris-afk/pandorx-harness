// Package apply_skills publishes the skills of the chosen roles into the
// agents the person chose.
//
// The apply is a layer, not an edit. Pandorx writes the canonical file of
// every skill once — ~/.agents/skills/<id>/SKILL.md — and each agent
// receives the reference its runtime supports: the file itself for the
// agents that scan the shared layer, a link for the ones that insist on
// their own prefix, an entry in an index for the ones that have one.
//
// Everything it writes is recorded in the manifest of the agents, and only
// what the manifest records is undone. A file the person owns is never
// overwritten and never deleted.
package apply_skills

import (
	"context"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// Manifest is the record of what the person chose and of what pandorx
// published.
type Manifest interface {
	// Read reads the manifest of the machine. The second value says
	// whether it exists: a machine that never ran the setup has no
	// manifest, and that is not an error.
	Read(ctx context.Context) (agents.Manifest, bool, error)
	// Write writes the manifest of the machine.
	Write(ctx context.Context, manifest agents.Manifest) error
}

// Catalog is where the skills, roles and MCP servers live.
type Catalog interface {
	// ListSkills returns the skills the catalog holds.
	ListSkills(ctx context.Context) ([]governance.Skill, error)
	// ListAgentProfiles returns the roles the catalog holds.
	ListAgentProfiles(ctx context.Context) ([]governance.AgentProfile, error)
	// ListMCPServers returns the MCP servers the catalog holds.
	ListMCPServers(ctx context.Context) ([]governance.MCPServer, error)
}

// Environment tells the service where the home of the machine is and what
// the environment holds.
type Environment interface {
	// HomeDir returns the home directory of the person.
	HomeDir() (string, error)
	// Env returns the value of an environment variable, or an empty string
	// when it is unset.
	Env(name string) string
}
