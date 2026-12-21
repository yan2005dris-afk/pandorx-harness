package capabilities

import (
	"context"
)

// CatalogReader is the read side of the catalog boundary.
//
// The Repository embeds it, so every repository can be read. A reader on its
// own is what a composition of catalogs needs: the layered catalog reads the
// catalog of a project over the global catalog of the machine.
type CatalogReader interface {
	ListSkills(context.Context) ([]Skill, error)
	ListMCPServers(context.Context) ([]MCPServer, error)
	ListAgentProfiles(context.Context) ([]AgentProfile, error)
	GetAgentProfile(context.Context, string) (AgentProfile, error)
}

// Repository is the catalog boundary used by capability management.
type Repository interface {
	CatalogReader
	RegisterSkill(context.Context, Skill) error
	RegisterMCPServer(context.Context, MCPServer) error
	RegisterAgentProfile(context.Context, AgentProfile) error
	GetSkill(context.Context, string) (Skill, error)
	GetMCPServer(context.Context, string) (MCPServer, error)
	UpdateSkill(context.Context, Skill) error
	UpdateMCPServer(context.Context, MCPServer) error
	UpdateAgentProfile(context.Context, AgentProfile) error
	DeleteSkill(context.Context, string) error
	DeleteMCPServer(context.Context, string) error
	DeleteAgentProfile(context.Context, string) error
}
