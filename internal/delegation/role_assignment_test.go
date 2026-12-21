package delegation

import (
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/config"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
)

func TestApplyRoleAssignmentWinsOverTheCatalogProfile(t *testing.T) {
	cfg := runner.DelegateConfig{
		RoleAssignments: config.RoleAssignments{
			ReviewerModel: "opencode/nemotron-3.5-lightning-free",
		},
		ModelProviders: map[string]string{
			"opencode/nemotron-3.5-lightning-free": "opencode",
		},
	}
	profile := capabilities.AgentProfile{ID: "reviewer", Provider: "minimax", Model: "MiniMax-M3"}

	got := applyRoleAssignment(cfg, profile, "reviewer")

	if got.Provider != "opencode" || got.Model != "opencode/nemotron-3.5-lightning-free" {
		t.Fatalf("profile = %s/%s, want opencode/opencode/nemotron-3.5-lightning-free", got.Provider, got.Model)
	}
	if got.ID != profile.ID {
		t.Fatalf("role id = %q, want %q: the assignment changes the model, not the role", got.ID, profile.ID)
	}
}

func TestApplyRoleAssignmentKeepsTheProfileWhenTheRoleWasNotConfigured(t *testing.T) {
	cfg := runner.DelegateConfig{
		RoleAssignments: config.RoleAssignments{},
		ModelProviders: map[string]string{
			"claude-opus-4-8": "claude",
		},
	}
	profile := capabilities.AgentProfile{ID: "implementer", Provider: "junie", Model: "junie/junie-lite"}

	got := applyRoleAssignment(cfg, profile, "implementer")

	if got.Provider != profile.Provider || got.Model != profile.Model || got.ID != profile.ID {
		t.Fatalf("profile = %s/%s (%s), want the catalog profile %s/%s (%s)", got.Provider, got.Model, got.ID, profile.Provider, profile.Model, profile.ID)
	}
}

func TestApplyRoleAssignmentWarnsAndKeepsTheProfileForAnUnknownModel(t *testing.T) {
	var warnings []string
	cfg := runner.DelegateConfig{
		RoleAssignments: config.RoleAssignments{ImplementerModel: "model-that-no-longer-exists"},
		ModelProviders:  map[string]string{"junie/junie-lite": "junie"},
		Warn:            func(message string) { warnings = append(warnings, message) },
	}
	profile := capabilities.AgentProfile{ID: "implementer", Provider: "junie", Model: "junie/junie-lite"}

	got := applyRoleAssignment(cfg, profile, "implementer")

	if got.Provider != profile.Provider || got.Model != profile.Model {
		t.Fatalf("profile = %s/%s, want the catalog profile %s/%s", got.Provider, got.Model, profile.Provider, profile.Model)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "model-that-no-longer-exists") {
		t.Fatalf("warnings = %#v, want one line naming the unknown model", warnings)
	}
}

func TestAssignedModelForRoleIgnoresRolesWithoutAnAssignment(t *testing.T) {
	assignments := config.RoleAssignments{OrchestratorModel: "claude-opus-4-8"}

	if got := assignedModelForRole(assignments, "orchestrator"); got != "claude-opus-4-8" {
		t.Fatalf("orchestrator model = %q", got)
	}
	if got := assignedModelForRole(assignments, "reviewer"); got != "" {
		t.Fatalf("reviewer model = %q, want empty", got)
	}
	if got := assignedModelForRole(assignments, "lens:specs-contract"); got != "" {
		t.Fatalf("lens model = %q, want empty", got)
	}
}
