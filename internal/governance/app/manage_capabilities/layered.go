package manage_capabilities

import (
	"context"
	"fmt"
	"sort"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// LayeredCatalog reads the capability catalog of a project over the global
// catalog of the machine.
//
// The project is the authority: a record it holds wins. The global catalog is
// the floor: a record that only exists there is still visible, and a role that
// exists in both is merged, so a project can specialise a machine-wide role
// without restating it.
//
// It is read-only. Writing belongs to one catalog at a time: a capability
// registered in a project belongs to that project, and a capability that
// belongs to the machine is written to the global catalog directly.
//
// Each catalog keeps its own references self consistent: a catalog refuses to
// register a role that references a capability it does not hold. A project role
// therefore references project capabilities and a global role references global
// ones, and the merge is what lets both apply at once.
type LayeredCatalog struct {
	project CatalogReader
	global  CatalogReader
}

// NewLayeredCatalog reads the project catalog over the global one.
func NewLayeredCatalog(project, global CatalogReader) (*LayeredCatalog, error) {
	if project == nil {
		return nil, fmt.Errorf("layered catalog: project catalog is required")
	}
	if global == nil {
		return nil, fmt.Errorf("layered catalog: global catalog is required")
	}
	return &LayeredCatalog{project: project, global: global}, nil
}

// GetAgentProfile returns the profile of a role.
//
// When the role exists in both catalogs, every field the project declares wins,
// and the capabilities the global role references are kept: the project ones
// first. The tool allowlist is the exception: it is a restriction, so the
// project one replaces the global one instead of widening it.
func (c *LayeredCatalog) GetAgentProfile(ctx context.Context, id string) (governance.AgentProfile, error) {
	profiles, err := c.ListAgentProfiles(ctx)
	if err != nil {
		return governance.AgentProfile{}, err
	}
	for _, p := range profiles {
		if p.ID == id {
			return p, nil
		}
	}
	return governance.AgentProfile{}, fmt.Errorf("%w: agent profile %q", governance.ErrCapabilityNotFound, id)
}

// ListAgentProfiles returns every role, merged and ordered by id.
func (c *LayeredCatalog) ListAgentProfiles(ctx context.Context) ([]governance.AgentProfile, error) {
	profiles, _, err := c.ListAgentProfilesWithSources(ctx)
	return profiles, err
}

// ListAgentProfilesWithSources reports which effective roles belong to the workspace.
// A runtime-only override of a global profile inherits the global role.
func (c *LayeredCatalog) ListAgentProfilesWithSources(ctx context.Context) ([]governance.AgentProfile, map[string]bool, error) {
	project, err := c.project.ListAgentProfiles(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("layered catalog: list project agent profiles: %w", err)
	}
	global, err := c.global.ListAgentProfiles(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("layered catalog: list global agent profiles: %w", err)
	}

	workspaceIDs := make(map[string]bool, len(project))
	byID := map[string]governance.AgentProfile{}
	for _, p := range global {
		byID[p.ID] = p
	}
	for _, p := range project {
		if base, ok := byID[p.ID]; ok {
			workspaceIDs[p.ID] = p.Description != "" || p.SkillIDs != nil || p.MCPServerIDs != nil || p.ToolAllowlist != nil
			byID[p.ID] = mergeAgentProfiles(p, base)
			continue
		}
		workspaceIDs[p.ID] = true
		byID[p.ID] = p
	}

	out := make([]governance.AgentProfile, 0, len(byID))
	for _, p := range byID {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, workspaceIDs, nil
}

// ListSkills returns every skill, with the project one winning a name clash.
func (c *LayeredCatalog) ListSkills(ctx context.Context) ([]governance.Skill, error) {
	project, err := c.project.ListSkills(ctx)
	if err != nil {
		return nil, fmt.Errorf("layered catalog: list project skills: %w", err)
	}
	global, err := c.global.ListSkills(ctx)
	if err != nil {
		return nil, fmt.Errorf("layered catalog: list global skills: %w", err)
	}
	return mergeSkills(project, global), nil
}

// ListMCPServers returns every MCP server, with the project one winning a
// name clash.
func (c *LayeredCatalog) ListMCPServers(ctx context.Context) ([]governance.MCPServer, error) {
	project, err := c.project.ListMCPServers(ctx)
	if err != nil {
		return nil, fmt.Errorf("layered catalog: list project MCP servers: %w", err)
	}
	global, err := c.global.ListMCPServers(ctx)
	if err != nil {
		return nil, fmt.Errorf("layered catalog: list global MCP servers: %w", err)
	}
	return mergeMCPServers(project, global), nil
}

// ResolveProfile loads a role and every capability it references.
func (c *LayeredCatalog) ResolveProfile(ctx context.Context, id string) (governance.ResolvedCapabilities, error) {
	return resolveProfile(ctx, c, id)
}

// mergeAgentProfiles combines the profile of a project with the profile of the
// same role in the global catalog.
//
// Provider and Model always come from the global catalog: a project cannot
// override which runtime runs a role. The rest of the specialization
// (skills, MCP servers, tool allowlist, description) still merges normally.
func mergeAgentProfiles(project, global governance.AgentProfile) governance.AgentProfile {
	merged := global
	merged.ID = project.ID
	merged.Version = project.Version
	if project.Description != "" {
		merged.Description = project.Description
	}
	if project.Source != "" {
		merged.Source = project.Source
	}
	// Provider and Model are intentionally NOT overridden by the project.
	// They always come from the global catalog (already in `merged` from
	// the `merged := global` copy above).
	if len(project.ToolAllowlist) > 0 {
		// The slice is copied: the returned profile must not alias the
		// stored record, or a caller that edits it would corrupt the
		// catalog it came from.
		merged.ToolAllowlist = append([]string(nil), project.ToolAllowlist...)
	}
	merged.ProviderDefaults = mergeProviderDefaults(project.ProviderDefaults, global.ProviderDefaults)
	merged.SkillIDs = mergeCapabilityIDs(project.SkillIDs, global.SkillIDs)
	merged.MCPServerIDs = mergeCapabilityIDs(project.MCPServerIDs, global.MCPServerIDs)
	return merged
}

// mergeCapabilityIDs keeps the references of the project first and adds the
// ones the global role declares that the project does not. A profile rejects
// a duplicate reference, so the union is deduplicated.
func mergeCapabilityIDs(project, global []string) []string {
	out := make([]string, 0, len(project)+len(global))
	seen := map[string]bool{}
	for _, id := range append(append([]string{}, project...), global...) {
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// mergeProviderDefaults keeps every default of the global role and lets the
// project override the ones it declares.
func mergeProviderDefaults(project, global map[string]string) map[string]string {
	if len(project) == 0 && len(global) == 0 {
		return nil
	}
	out := make(map[string]string, len(project)+len(global))
	for k, v := range global {
		out[k] = v
	}
	for k, v := range project {
		out[k] = v
	}
	return out
}

func mergeSkills(project, global []governance.Skill) []governance.Skill {
	byID := map[string]governance.Skill{}
	for _, s := range global {
		byID[s.ID] = s
	}
	for _, s := range project {
		byID[s.ID] = s
	}
	out := make([]governance.Skill, 0, len(byID))
	for _, s := range byID {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func mergeMCPServers(project, global []governance.MCPServer) []governance.MCPServer {
	byID := map[string]governance.MCPServer{}
	for _, s := range global {
		byID[s.ID] = s
	}
	for _, s := range project {
		byID[s.ID] = s
	}
	out := make([]governance.MCPServer, 0, len(byID))
	for _, s := range byID {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
