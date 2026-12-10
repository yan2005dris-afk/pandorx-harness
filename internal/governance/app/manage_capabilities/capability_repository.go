package manage_capabilities

import (
	"context"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// CatalogReader is the read side of the catalog boundary.
//
// The Repository embeds it, so every repository can be read. A reader on its
// own is what a composition of catalogs needs: the layered catalog reads the
// catalog of a project over the global catalog of the machine.
type CatalogReader interface {
	ListSkills(context.Context) ([]governance.Skill, error)
	ListMCPServers(context.Context) ([]governance.MCPServer, error)
	ListAgentProfiles(context.Context) ([]governance.AgentProfile, error)
	GetAgentProfile(context.Context, string) (governance.AgentProfile, error)
}

// Repository is the catalog boundary used by capability management.
type Repository interface {
	CatalogReader
	RegisterSkill(context.Context, governance.Skill) error
	RegisterMCPServer(context.Context, governance.MCPServer) error
	RegisterAgentProfile(context.Context, governance.AgentProfile) error
	GetSkill(context.Context, string) (governance.Skill, error)
	GetMCPServer(context.Context, string) (governance.MCPServer, error)
	UpdateSkill(context.Context, governance.Skill) error
	UpdateMCPServer(context.Context, governance.MCPServer) error
	UpdateAgentProfile(context.Context, governance.AgentProfile) error
	DeleteSkill(context.Context, string) error
	DeleteMCPServer(context.Context, string) error
	DeleteAgentProfile(context.Context, string) error
}
