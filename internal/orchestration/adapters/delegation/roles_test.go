package delegation

import (
	"context"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_capabilities"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func catalogWithRoles(t *testing.T, ids ...string) manage_capabilities.CatalogReader {
	t.Helper()
	catalog := manage_capabilities.NewMemoryRepository()
	for _, id := range ids {
		if err := catalog.RegisterSkill(context.Background(), governance.Skill{ID: id + "-skill", Version: "1"}); err != nil {
			t.Fatalf("register skill: %v", err)
		}
		if err := catalog.RegisterAgentProfile(context.Background(), governance.AgentProfile{
			ID: id, Version: "1.0.0", Provider: "mock", Model: "a-model",
			SkillIDs: []string{id + "-skill"},
		}); err != nil {
			t.Fatalf("register role %q: %v", id, err)
		}
	}
	return catalog
}

func TestListRolesReportsTheLayerAndKeepsExistingFields(t *testing.T) {
	workspaceCatalog := catalogWithRoles(t, "implementer")
	globalCatalog := catalogWithRoles(t, "implementer", "reviewer")
	layered, err := manage_capabilities.NewLayeredCatalog(workspaceCatalog, globalCatalog)
	if err != nil {
		t.Fatalf("layered catalog: %v", err)
	}
	cfg := Config{Catalog: layered, WorkspaceCatalog: workspaceCatalog}

	out, err := ListRoles(context.Background(), &cfg)
	if err != nil {
		t.Fatalf("list roles: %v", err)
	}
	if len(out.Roles) != 2 {
		t.Fatalf("roles = %+v, want two catalog roles", out.Roles)
	}
	sources := make(map[string]string, len(out.Roles))
	for _, role := range out.Roles {
		sources[role.ID] = role.Source
		if role.ID == "" || role.Provider == "" || role.Model == "" {
			t.Errorf("role lost an existing field: %+v", role)
		}
	}
	if sources["implementer"] != RoleSourceWorkspace {
		t.Errorf("implementer source = %q, want %q", sources["implementer"], RoleSourceWorkspace)
	}
	if sources["reviewer"] != RoleSourceGlobal {
		t.Errorf("reviewer source = %q, want %q", sources["reviewer"], RoleSourceGlobal)
	}
}
