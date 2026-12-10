package manage_capabilities_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_capabilities"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
)

// brokenCatalog is a catalog whose list calls fail. A broken store must not
// be read as an absence.
type brokenCatalog struct {
	profilesErr error
	skillsErr   error
	serversErr  error
}

func (b *brokenCatalog) ListSkills(context.Context) ([]governance.Skill, error) {
	return nil, b.skillsErr
}
func (b *brokenCatalog) ListMCPServers(context.Context) ([]governance.MCPServer, error) {
	return nil, b.serversErr
}
func (b *brokenCatalog) ListAgentProfiles(context.Context) ([]governance.AgentProfile, error) {
	return nil, b.profilesErr
}
func (b *brokenCatalog) GetAgentProfile(_ context.Context, id string) (governance.AgentProfile, error) {
	return governance.AgentProfile{}, fmt.Errorf("agent profile %q not found", id)
}

func TestLayeredCatalogMergeIsExactlyAsSpecified(t *testing.T) {
	ctx := context.Background()
	project := manage_capabilities.NewMemoryRepository()
	global := manage_capabilities.NewMemoryRepository()
	for _, r := range []struct {
		repo       *manage_capabilities.MemoryRepository
		skill      string
		server     string
		profile    governance.AgentProfile
		extraSkill string
	}{
		{repo: project, skill: "pskill", server: "pmcp", extraSkill: "shared",
			profile: governance.AgentProfile{ID: "implementer", Version: "2.0.0", Description: "project-desc", Source: "project-src",
				Provider: "antigravity", Model: "gemini-2.5-flash",
				ProviderDefaults: map[string]string{"a": "project", "b": "project"},
				SkillIDs:         []string{"pskill", "shared"}, MCPServerIDs: []string{"pmcp"}, ToolAllowlist: []string{"read"}}},
		{repo: global, skill: "gskill", server: "gmcp", extraSkill: "shared",
			profile: governance.AgentProfile{ID: "implementer", Version: "1.0.0", Description: "global-desc", Source: "global-src",
				Provider: "claude", Model: "claude-opus",
				ProviderDefaults: map[string]string{"a": "global", "c": "global"},
				SkillIDs:         []string{"gskill", "shared"}, MCPServerIDs: []string{"gmcp"}, ToolAllowlist: []string{"read", "write"}}},
	} {
		if err := r.repo.RegisterSkill(ctx, governance.Skill{ID: r.skill, Version: "1"}); err != nil {
			t.Fatalf("register skill %q: %v", r.skill, err)
		}
		if err := r.repo.RegisterSkill(ctx, governance.Skill{ID: r.extraSkill, Version: "1"}); err != nil {
			t.Fatalf("register skill %q: %v", r.extraSkill, err)
		}
		if err := r.repo.RegisterMCPServer(ctx, governance.MCPServer{ID: r.server, Version: "1", Transport: governance.MCPTransportHTTP, URL: "https://example.test"}); err != nil {
			t.Fatalf("register server %q: %v", r.server, err)
		}
		if err := r.repo.RegisterAgentProfile(ctx, r.profile); err != nil {
			t.Fatalf("register profile: %v", err)
		}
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
	if got.Description != "project-desc" {
		t.Errorf("description = %q, want the project one", got.Description)
	}
	if got.Source != "project-src" {
		t.Errorf("source = %q, want the project one", got.Source)
	}
	if got.Version != "2.0.0" {
		t.Errorf("version = %q, want the project one", got.Version)
	}
	wantSkills := []string{"pskill", "shared", "gskill"}
	if fmt.Sprint(got.SkillIDs) != fmt.Sprint(wantSkills) {
		t.Errorf("skill ids = %v, want %v: the project ones first, the global ones kept, deduplicated", got.SkillIDs, wantSkills)
	}
	wantServers := []string{"pmcp", "gmcp"}
	if fmt.Sprint(got.MCPServerIDs) != fmt.Sprint(wantServers) {
		t.Errorf("mcp server ids = %v, want %v", got.MCPServerIDs, wantServers)
	}
	if fmt.Sprint(got.ToolAllowlist) != fmt.Sprint([]string{"read"}) {
		t.Errorf("tool allowlist = %v, want [read]: the project one replaces the global one, it must not widen it", got.ToolAllowlist)
	}
	wantDefaults := map[string]string{"a": "project", "b": "project", "c": "global"}
	if len(got.ProviderDefaults) != len(wantDefaults) {
		t.Fatalf("provider defaults = %v, want %v", got.ProviderDefaults, wantDefaults)
	}
	for k, v := range wantDefaults {
		if got.ProviderDefaults[k] != v {
			t.Errorf("provider default %q = %q, want %q", k, got.ProviderDefaults[k], v)
		}
	}
}

func TestLayeredCatalogPrecedenceIsNotInverted(t *testing.T) {
	ctx := context.Background()
	project := manage_capabilities.NewMemoryRepository()
	global := manage_capabilities.NewMemoryRepository()
	if err := project.RegisterAgentProfile(ctx, governance.AgentProfile{ID: "builder", Version: "1", Provider: "codex", Model: "gpt"}); err != nil {
		t.Fatalf("register project role: %v", err)
	}
	if err := global.RegisterAgentProfile(ctx, governance.AgentProfile{ID: "scout", Version: "1", Provider: "claude", Model: "haiku"}); err != nil {
		t.Fatalf("register global role: %v", err)
	}
	if err := project.RegisterAgentProfile(ctx, governance.AgentProfile{ID: "both", Version: "1", Provider: "antigravity", Model: "gemini"}); err != nil {
		t.Fatalf("register project role: %v", err)
	}
	if err := global.RegisterAgentProfile(ctx, governance.AgentProfile{ID: "both", Version: "1", Provider: "claude", Model: "opus"}); err != nil {
		t.Fatalf("register global role: %v", err)
	}

	layered := newLayered(t, project, global)
	if got, err := layered.GetAgentProfile(ctx, "builder"); err != nil || got.Provider != "codex" {
		t.Fatalf("project-only role = %+v, %v", got, err)
	}
	if got, err := layered.GetAgentProfile(ctx, "scout"); err != nil || got.Provider != "claude" {
		t.Fatalf("global-only role = %+v, %v", got, err)
	}
	got, err := layered.GetAgentProfile(ctx, "both")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	// S1: Provider and Model come from the global catalog, not the project.
	if got.Provider != "claude" || got.Model != "opus" {
		t.Fatalf("role in both catalogs = %+v, want the global runtime and model", got)
	}
}

func TestLayeredCatalogUnknownRoleIsNotFound(t *testing.T) {
	ctx := context.Background()
	layered := newLayered(t, manage_capabilities.NewMemoryRepository(), manage_capabilities.NewMemoryRepository())
	_, err := layered.GetAgentProfile(ctx, "nope")
	if !errors.Is(err, governance.ErrCapabilityNotFound) {
		t.Fatalf("error = %v, want one that matches ErrCapabilityNotFound", err)
	}
	_, err = layered.ResolveProfile(ctx, "nope")
	if !errors.Is(err, governance.ErrCapabilityNotFound) {
		t.Fatalf("error = %v, want one that matches ErrCapabilityNotFound", err)
	}
}

func TestLayeredCatalogBrokenStoreIsNotAnAbsence(t *testing.T) {
	ctx := context.Background()
	project := manage_capabilities.NewMemoryRepository()
	if err := project.RegisterAgentProfile(ctx, governance.AgentProfile{ID: "implementer", Version: "1", Provider: "claude"}); err != nil {
		t.Fatalf("register: %v", err)
	}

	brokenProfiles := newLayered(t, project, &brokenCatalog{profilesErr: errors.New("global catalog: disk on fire")})
	if _, err := brokenProfiles.GetAgentProfile(ctx, "implementer"); err == nil {
		t.Fatal("expected the failure of the global catalog, not an empty result")
	} else if errors.Is(err, governance.ErrCapabilityNotFound) {
		t.Fatalf("error = %v, want the failure of the store, not an absence", err)
	}

	brokenSkills := newLayered(t, project, &brokenCatalog{skillsErr: errors.New("global catalog: skills unreadable")})
	if _, err := brokenSkills.ResolveProfile(ctx, "implementer"); err == nil {
		t.Fatal("expected the failure of the global catalog, not an empty result")
	} else if errors.Is(err, governance.ErrCapabilityNotFound) {
		t.Fatalf("error = %v, want the failure of the store, not an absence", err)
	}
}

func TestLayeredCatalogKeepsEachCatalogSelfConsistent(t *testing.T) {
	ctx := context.Background()
	project := manage_capabilities.NewMemoryRepository()
	global := manage_capabilities.NewMemoryRepository()
	if err := global.RegisterSkill(ctx, governance.Skill{ID: "gskill", Version: "1"}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := global.RegisterMCPServer(ctx, governance.MCPServer{ID: "gmcp", Version: "1", Transport: governance.MCPTransportHTTP, URL: "https://example.test"}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := project.RegisterSkill(ctx, governance.Skill{ID: "pskill", Version: "1"}); err != nil {
		t.Fatalf("register: %v", err)
	}

	if err := project.RegisterAgentProfile(ctx, governance.AgentProfile{ID: "cross", Version: "1", SkillIDs: []string{"gskill"}}); err == nil {
		t.Fatal("a project role must not reference a skill that only the global catalog holds")
	}
	if err := global.RegisterAgentProfile(ctx, governance.AgentProfile{ID: "cross", Version: "1", SkillIDs: []string{"pskill"}}); err == nil {
		t.Fatal("a global role must not reference a skill that only the project catalog holds")
	}

	// a role that spans both catalogs resolves through the layer
	if err := project.RegisterAgentProfile(ctx, governance.AgentProfile{ID: "span", Version: "1", Provider: "claude"}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := global.RegisterAgentProfile(ctx, governance.AgentProfile{ID: "span", Version: "1", Provider: "claude", SkillIDs: []string{"gskill"}, MCPServerIDs: []string{"gmcp"}}); err != nil {
		t.Fatalf("register: %v", err)
	}
	layered := newLayered(t, project, global)
	resolved, err := layered.ResolveProfile(ctx, "span")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(resolved.Skills) != 1 || resolved.Skills[0].ID != "gskill" {
		t.Fatalf("resolved skills = %+v, want the global one", resolved.Skills)
	}
	if len(resolved.MCPServers) != 1 || resolved.MCPServers[0].ID != "gmcp" {
		t.Fatalf("resolved MCP servers = %+v, want the global one", resolved.MCPServers)
	}
}

func TestLayeredCatalogListsEachRecordOnceSorted(t *testing.T) {
	ctx := context.Background()
	project := manage_capabilities.NewMemoryRepository()
	global := manage_capabilities.NewMemoryRepository()
	for _, r := range []*manage_capabilities.MemoryRepository{project, global} {
		if err := r.RegisterSkill(ctx, governance.Skill{ID: "shared", Version: "1"}); err != nil {
			t.Fatalf("register: %v", err)
		}
	}
	if err := global.RegisterSkill(ctx, governance.Skill{ID: "only-global", Version: "1"}); err != nil {
		t.Fatalf("register: %v", err)
	}

	layered := newLayered(t, project, global)
	skills, err := layered.ListSkills(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(skills) != 2 {
		t.Fatalf("skills = %d, want 2: the shared one is counted once", len(skills))
	}
	if skills[0].ID != "only-global" || skills[1].ID != "shared" {
		t.Fatalf("skills = %v, want them ordered by id", skills)
	}
}

func TestLayeredCatalogOverPersistentCatalogs(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	workspace, err := orchsqlite.Open(filepath.Join(home, "ws", ".pandorx", "pandorx.db"))
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	defer workspace.Close()
	globalSink, err := orchsqlite.OpenGlobalCatalog(home)
	if err != nil {
		t.Fatalf("open global: %v", err)
	}
	defer globalSink.Close()

	if err := workspace.RegisterSkill(ctx, governance.Skill{ID: "pskill", Version: "1"}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := globalSink.RegisterSkill(ctx, governance.Skill{ID: "gskill", Version: "1"}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := workspace.RegisterAgentProfile(ctx, governance.AgentProfile{ID: "implementer", Version: "2.0.0", Provider: "antigravity", Model: "gemini", SkillIDs: []string{"pskill"}}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := globalSink.RegisterAgentProfile(ctx, governance.AgentProfile{ID: "implementer", Version: "1.0.0", Provider: "claude", Model: "opus", SkillIDs: []string{"gskill"}}); err != nil {
		t.Fatalf("register: %v", err)
	}

	globalPath, err := orchsqlite.GlobalCatalogPath(home)
	if err != nil {
		t.Fatalf("global path: %v", err)
	}
	before := fileDigest(t, globalPath)

	layered := newLayered(t, workspace, globalSink)
	got, err := layered.GetAgentProfile(ctx, "implementer")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	// S1: Provider and Model come from the global catalog.
	if got.Provider != "claude" || got.Model != "opus" {
		t.Fatalf("profile = %+v, want the global runtime and model", got)
	}
	if fmt.Sprint(got.SkillIDs) != fmt.Sprint([]string{"pskill", "gskill"}) {
		t.Fatalf("skill ids = %v, want the project one first and the global one kept", got.SkillIDs)
	}
	if _, err := layered.GetAgentProfile(ctx, "nope"); !errors.Is(err, governance.ErrCapabilityNotFound) {
		t.Fatalf("error = %v, want one that matches ErrCapabilityNotFound", err)
	}
	if after := fileDigest(t, globalPath); after != before {
		t.Fatalf("the global catalog changed across a read: %s -> %s", before, after)
	}
}

func fileDigest(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

// newLayered builds the layered catalog and fails the test when a catalog is
// missing.
func newLayered(t *testing.T, project, global manage_capabilities.CatalogReader) *manage_capabilities.LayeredCatalog {
	t.Helper()
	layered, err := manage_capabilities.NewLayeredCatalog(project, global)
	if err != nil {
		t.Fatalf("new layered catalog: %v", err)
	}
	return layered
}
