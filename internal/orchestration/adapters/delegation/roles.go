package delegation

import (
	"context"
	"fmt"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_capabilities"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"sort"
)

// The source of a role in the effective catalog.
const (
	// RoleSourceWorkspace is a role the catalog of the workspace holds.
	RoleSourceWorkspace = "workspace"
	// RoleSourceGlobal is a role that only the global catalog holds.
	RoleSourceGlobal = "global"
)

// RoleInfo describes a role the server may delegate to.
type RoleInfo struct {
	ID       string `json:"id" jsonschema:"the identifier of the role"`
	Provider string `json:"provider,omitempty" jsonschema:"the runtime that runs the role"`
	Model    string `json:"model,omitempty" jsonschema:"the model that runs the role"`
	// Source says the layer the role came from: "workspace" when the
	// catalog of the workspace holds it, "global" when only the global
	// catalog of the machine holds it.
	Source string `json:"source,omitempty" jsonschema:"the layer the role came from: workspace or global"`
}

// ListRolesOutput is the answer of the list_roles tool.
type ListRolesOutput struct {
	Providers          []string   `json:"providers" jsonschema:"the providers the server may run"`
	Roles              []RoleInfo `json:"roles" jsonschema:"the roles the catalog resolves"`
	AllowModelOverride bool       `json:"allow_model_override,omitempty" jsonschema:"whether dynamic model overrides via delegate are permitted"`
}

// ListRoles reports the registered providers and the roles of the catalog.
func ListRoles(ctx context.Context, cfg *Config) (ListRolesOutput, error) {
	out := ListRolesOutput{Providers: make([]string, 0, len(cfg.Providers)), Roles: []RoleInfo{}}
	for name := range cfg.Providers {
		out.Providers = append(out.Providers, name)
	}
	sort.Strings(out.Providers)

	if cfg.Catalog == nil {
		return out, nil
	}
	roles, err := RoleLayers(ctx, cfg)
	if err != nil {
		return ListRolesOutput{}, err
	}
	out.Roles = roles
	out.AllowModelOverride = cfg.AllowModelOverride
	return out, nil
}

// RoleLayers returns the roles of the catalog, each one with the layer it
// came from.
//
// The catalog of the workspace is the authority and the global catalog of the
// machine is the floor: a role the workspace holds comes from the workspace,
// and one that only the machine holds comes from the machine. The merge
// itself is not reimplemented here: the layered catalog already resolves the
// role, and this only says where it was found.
func RoleLayers(ctx context.Context, cfg *Config) ([]RoleInfo, error) {
	var profiles []governance.AgentProfile
	var workspace map[string]bool
	var err error
	if layered, ok := cfg.Catalog.(*manage_capabilities.LayeredCatalog); ok {
		profiles, workspace, err = layered.ListAgentProfilesWithSources(ctx)
	} else {
		profiles, err = cfg.Catalog.ListAgentProfiles(ctx)
		if err == nil {
			workspace, err = workspaceRoleIDs(ctx, cfg)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("list the roles: %w", err)
	}
	out := make([]RoleInfo, 0, len(profiles))
	for _, p := range profiles {
		info := RoleInfo{ID: p.ID, Provider: p.Provider, Model: p.Model}
		if workspace != nil {
			if workspace[p.ID] {
				info.Source = RoleSourceWorkspace
			} else {
				info.Source = RoleSourceGlobal
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// workspaceRoleIDs returns the identifiers of the roles the catalog of the
// workspace holds.
//
// It is nil when the server was not given the catalog of the workspace: the
// layer of a role is then unknown, and the role says nothing about it.
//
// A role that exists in the workspace catalog only because of a minimal
// Provider/Model override is not counted: the override is retired and the
// role should resolve from the global catalog.
func workspaceRoleIDs(ctx context.Context, cfg *Config) (map[string]bool, error) {
	if cfg.WorkspaceCatalog == nil {
		return nil, nil
	}
	profiles, err := cfg.WorkspaceCatalog.ListAgentProfiles(ctx)
	if err != nil {
		return nil, fmt.Errorf("mcp server: list the roles of the workspace: %w", err)
	}
	ids := make(map[string]bool, len(profiles))
	for _, p := range profiles {
		// Skip minimal overrides: a profile with only Provider/Model and
		// no skills, MCP servers, allowlist or description is noise from
		// the retired project-level model override.
		if isMinimalWorkspaceProfile(p) {
			continue
		}
		ids[p.ID] = true
	}
	return ids, nil
}

// isMinimalWorkspaceProfile reports whether the profile is a minimal
// Provider/Model override with no meaningful project specialization.
func isMinimalWorkspaceProfile(p governance.AgentProfile) bool {
	return p.SkillIDs == nil &&
		p.MCPServerIDs == nil &&
		p.ToolAllowlist == nil &&
		p.Description == ""
}
