package manage_capabilities

import (
	"context"
	"errors"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func profile(id string, mutate func(*governance.AgentProfile)) governance.AgentProfile {
	p := governance.AgentProfile{ID: id, Version: "1.0.0"}
	if mutate != nil {
		mutate(&p)
	}
	return p
}

func skill(id string) governance.Skill {
	return governance.Skill{ID: id, Version: "1.0.0"}
}

func server(id string) governance.MCPServer {
	return governance.MCPServer{ID: id, Version: "1.0.0", Transport: governance.MCPTransportStdio, Command: []string{id}}
}

func TestLayeredCatalogGetAgentProfile(t *testing.T) {
	ctx := context.Background()

	t.Run("returns the project profile when only the project has the role", func(t *testing.T) {
		project := NewMemoryRepository()
		global := NewMemoryRepository()
		if err := project.RegisterSkill(ctx, skill("project-skill")); err != nil {
			t.Fatalf("register skill: %v", err)
		}
		if err := project.RegisterAgentProfile(ctx, profile("implementer", func(p *governance.AgentProfile) {
			p.SkillIDs = []string{"project-skill"}
		})); err != nil {
			t.Fatalf("register: %v", err)
		}

		layered := newLayered(t, project, global)
		got, err := layered.GetAgentProfile(ctx, "implementer")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		// When only the project has the role (no global counterpart), the
		// profile is returned as-is: there is nothing to merge against.
		if len(got.SkillIDs) != 1 || got.SkillIDs[0] != "project-skill" {
			t.Fatalf("skill ids = %v, want project-skill", got.SkillIDs)
		}
	})

	t.Run("returns the global profile when only the global has the role", func(t *testing.T) {
		project := NewMemoryRepository()
		global := NewMemoryRepository()
		if err := global.RegisterAgentProfile(ctx, profile("scout", func(p *governance.AgentProfile) {
			p.Provider = "claude"
		})); err != nil {
			t.Fatalf("register: %v", err)
		}

		layered := newLayered(t, project, global)
		got, err := layered.GetAgentProfile(ctx, "scout")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		if got.Provider != "claude" {
			t.Fatalf("provider = %q, want claude", got.Provider)
		}
	})

	t.Run("merges the two when both have the role", func(t *testing.T) {
		project := NewMemoryRepository()
		global := NewMemoryRepository()
		if err := project.RegisterSkill(ctx, skill("project-skill")); err != nil {
			t.Fatalf("register project skill: %v", err)
		}
		if err := global.RegisterSkill(ctx, skill("global-skill")); err != nil {
			t.Fatalf("register global skill: %v", err)
		}
		if err := global.RegisterMCPServer(ctx, server("global-mcp")); err != nil {
			t.Fatalf("register global server: %v", err)
		}
		if err := project.RegisterAgentProfile(ctx, profile("implementer", func(p *governance.AgentProfile) {
			p.Provider = "antigravity"
			p.Model = "gemini-2.5-flash"
			p.SkillIDs = []string{"project-skill"}
			p.ToolAllowlist = []string{"read"}
		})); err != nil {
			t.Fatalf("register project: %v", err)
		}
		if err := global.RegisterAgentProfile(ctx, profile("implementer", func(p *governance.AgentProfile) {
			p.Provider = "claude"
			p.Model = "claude-opus"
			p.SkillIDs = []string{"global-skill"}
			p.MCPServerIDs = []string{"global-mcp"}
			p.ToolAllowlist = []string{"read", "write"}
		})); err != nil {
			t.Fatalf("register global: %v", err)
		}

		layered := newLayered(t, project, global)
		got, err := layered.GetAgentProfile(ctx, "implementer")
		if err != nil {
			t.Fatalf("get: %v", err)
		}

		// S1: Provider and Model always come from the global catalog.
		if got.Provider != "claude" {
			t.Errorf("provider = %q, want the global one (claude)", got.Provider)
		}
		if got.Model != "claude-opus" {
			t.Errorf("model = %q, want the global one (claude-opus)", got.Model)
		}
		if len(got.SkillIDs) != 2 || got.SkillIDs[0] != "project-skill" || got.SkillIDs[1] != "global-skill" {
			t.Errorf("skill ids = %v, want the project one first and the global one kept", got.SkillIDs)
		}
		if len(got.MCPServerIDs) != 1 || got.MCPServerIDs[0] != "global-mcp" {
			t.Errorf("mcp server ids = %v, want the global one kept", got.MCPServerIDs)
		}
		if len(got.ToolAllowlist) != 1 || got.ToolAllowlist[0] != "read" {
			t.Errorf("tool allowlist = %v, want the project one: an allowlist is a restriction and must not widen", got.ToolAllowlist)
		}
	})

	t.Run("project Provider and Model are ignored even when global has none", func(t *testing.T) {
		project := NewMemoryRepository()
		global := NewMemoryRepository()
		if err := project.RegisterAgentProfile(ctx, profile("implementer", func(p *governance.AgentProfile) {
			p.Provider = "antigravity"
			p.Model = "gemini-2.5-flash"
		})); err != nil {
			t.Fatalf("register project: %v", err)
		}
		if err := global.RegisterAgentProfile(ctx, profile("implementer", nil)); err != nil {
			t.Fatalf("register global: %v", err)
		}

		layered := newLayered(t, project, global)
		got, err := layered.GetAgentProfile(ctx, "implementer")
		if err != nil {
			t.Fatalf("get: %v", err)
		}

		// Provider and Model should be empty (from global), not from project.
		if got.Provider != "" {
			t.Errorf("provider = %q, want empty (global has none)", got.Provider)
		}
		if got.Model != "" {
			t.Errorf("model = %q, want empty (global has none)", got.Model)
		}
	})

	t.Run("each catalog keeps its own references self consistent", func(t *testing.T) {
		project := NewMemoryRepository()
		global := NewMemoryRepository()
		if err := global.RegisterSkill(ctx, skill("global-skill")); err != nil {
			t.Fatalf("register global skill: %v", err)
		}

		err := project.RegisterAgentProfile(ctx, profile("implementer", func(p *governance.AgentProfile) {
			p.SkillIDs = []string{"global-skill"}
		}))
		if err == nil {
			t.Fatal("a project role must not reference a skill that only the global catalog holds")
		}
	})

	t.Run("reports a role that neither catalog has", func(t *testing.T) {
		layered := newLayered(t, NewMemoryRepository(), NewMemoryRepository())
		_, err := layered.GetAgentProfile(ctx, "nope")
		if err == nil {
			t.Fatal("expected an error for an unknown role")
		}
		if !errors.Is(err, governance.ErrCapabilityNotFound) {
			t.Fatalf("error = %v, want one that matches ErrCapabilityNotFound", err)
		}
	})
}

func TestLayeredCatalogLists(t *testing.T) {
	ctx := context.Background()

	t.Run("lists each record once, with the project one winning a name clash", func(t *testing.T) {
		project := NewMemoryRepository()
		global := NewMemoryRepository()
		if err := project.RegisterSkill(ctx, skill("shared")); err != nil {
			t.Fatalf("register: %v", err)
		}
		if err := global.RegisterSkill(ctx, skill("shared")); err != nil {
			t.Fatalf("register: %v", err)
		}
		if err := global.RegisterSkill(ctx, skill("only-global")); err != nil {
			t.Fatalf("register: %v", err)
		}

		layered := newLayered(t, project, global)
		got, err := layered.ListSkills(ctx)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("skills = %d, want 2: the shared one is counted once", len(got))
		}
		if got[0].ID != "only-global" || got[1].ID != "shared" {
			t.Fatalf("skills = %v, want them ordered by id", got)
		}
	})

	t.Run("merges the provider defaults of the project over the global ones", func(t *testing.T) {
		project := NewMemoryRepository()
		global := NewMemoryRepository()
		if err := project.RegisterAgentProfile(ctx, profile("implementer", func(p *governance.AgentProfile) {
			p.ProviderDefaults = map[string]string{"a": "project", "b": "project"}
		})); err != nil {
			t.Fatalf("register: %v", err)
		}
		if err := global.RegisterAgentProfile(ctx, profile("implementer", func(p *governance.AgentProfile) {
			p.ProviderDefaults = map[string]string{"a": "global", "c": "global"}
		})); err != nil {
			t.Fatalf("register: %v", err)
		}

		layered := newLayered(t, project, global)
		got, err := layered.GetAgentProfile(ctx, "implementer")
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		want := map[string]string{"a": "project", "b": "project", "c": "global"}
		if len(got.ProviderDefaults) != len(want) {
			t.Fatalf("defaults = %v, want %v", got.ProviderDefaults, want)
		}
		for k, v := range want {
			if got.ProviderDefaults[k] != v {
				t.Errorf("default %q = %q, want %q", k, got.ProviderDefaults[k], v)
			}
		}
	})
}

func TestLayeredCatalogResolveProfile(t *testing.T) {
	ctx := context.Background()

	t.Run("resolves a role that spans both catalogs", func(t *testing.T) {
		project := NewMemoryRepository()
		global := NewMemoryRepository()
		if err := project.RegisterSkill(ctx, skill("project-skill")); err != nil {
			t.Fatalf("register skill: %v", err)
		}
		if err := global.RegisterSkill(ctx, skill("global-skill")); err != nil {
			t.Fatalf("register skill: %v", err)
		}
		if err := global.RegisterMCPServer(ctx, server("global-mcp")); err != nil {
			t.Fatalf("register server: %v", err)
		}
		if err := project.RegisterAgentProfile(ctx, profile("implementer", func(p *governance.AgentProfile) {
			p.SkillIDs = []string{"project-skill"}
		})); err != nil {
			t.Fatalf("register profile: %v", err)
		}
		if err := global.RegisterAgentProfile(ctx, profile("implementer", func(p *governance.AgentProfile) {
			p.SkillIDs = []string{"global-skill"}
			p.MCPServerIDs = []string{"global-mcp"}
		})); err != nil {
			t.Fatalf("register profile: %v", err)
		}

		layered := newLayered(t, project, global)
		resolved, err := layered.ResolveProfile(ctx, "implementer")
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if len(resolved.Skills) != 2 {
			t.Fatalf("resolved skills = %+v, want both catalogs", resolved.Skills)
		}
		if len(resolved.MCPServers) != 1 {
			t.Fatalf("resolved MCP servers = %+v, want the global one", resolved.MCPServers)
		}
	})

	t.Run("the catalog refuses a role with a dangling skill reference", func(t *testing.T) {
		project := NewMemoryRepository()
		if err := project.RegisterAgentProfile(ctx, profile("implementer", func(p *governance.AgentProfile) {
			p.SkillIDs = []string{"missing"}
		})); err == nil {
			t.Fatal("expected the catalog to refuse a profile that references a skill that does not exist")
		}
	})
}

// newLayered builds the layered catalog and fails the test when a catalog is
// missing.
func newLayered(t *testing.T, project, global CatalogReader) *LayeredCatalog {
	t.Helper()
	layered, err := NewLayeredCatalog(project, global)
	if err != nil {
		t.Fatalf("new layered catalog: %v", err)
	}
	return layered
}
