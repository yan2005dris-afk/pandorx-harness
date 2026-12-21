package capabilities

import (
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/config"
)

// TestBuiltinRolesAreTheThreeProductRoles pins the identifiers and execution
// order of the shipped product roles.
func TestBuiltinRolesAreTheThreeProductRoles(t *testing.T) {
	want := []string{"orchestrator", "implementer", "reviewer"}
	roles := BuiltinRoles()
	if len(roles) != len(want) {
		t.Fatalf("the catalog holds %d roles, want %d", len(roles), len(want))
	}
	for i, role := range roles {
		if role.ID != want[i] {
			t.Errorf("role %d = %q, want %q", i, role.ID, want[i])
		}
	}
}

// TestBuiltinRolesAgreeWithTheConfigurationDefaults keeps the catalog and the
// configuration from disagreeing before anybody touches either: the roles
// carry the same models the configuration defaults to.
func TestBuiltinRolesAgreeWithTheConfigurationDefaults(t *testing.T) {
	assignments := (&config.Config{}).EffectiveRoleAssignments()
	want := map[string]string{
		"orchestrator": assignments.OrchestratorModel,
		"implementer":  assignments.ImplementerModel,
		"reviewer":     assignments.ReviewerModel,
	}
	for _, role := range BuiltinRoles() {
		expected, ok := want[role.ID]
		if !ok {
			t.Errorf("the catalog holds an unexpected role %q", role.ID)
			continue
		}
		if role.Model != expected {
			t.Errorf("role %q carries the model %q, want the default %q", role.ID, role.Model, expected)
		}
	}
}

// TestBuiltinRolesUseTheProviderOfTheirModel keeps every role runnable: the
// provider of a role must be the provider of its model in the model catalog,
// or the role names a runtime that cannot serve the model.
func TestBuiltinRolesUseTheProviderOfTheirModel(t *testing.T) {
	catalog := config.DefaultModelCatalog()
	for _, role := range BuiltinRoles() {
		found := false
		for _, entry := range catalog {
			if entry.ID != role.Model {
				continue
			}
			found = true
			if entry.Provider != role.Provider {
				t.Errorf("role %q names the provider %q, but the model %q belongs to %q",
					role.ID, role.Provider, role.Model, entry.Provider)
			}
		}
		if !found {
			t.Errorf("role %q names the model %q, which the model catalog does not hold", role.ID, role.Model)
		}
	}
}

// TestBuiltinRolesAreValid keeps the shipped catalog registrable: a role that
// fails its own validation could never be seeded.
func TestBuiltinRolesAreValid(t *testing.T) {
	for _, role := range BuiltinRoles() {
		if err := role.Validate(); err != nil {
			t.Errorf("role %q is not valid: %v", role.ID, err)
		}
	}
}

// TestBuiltinRolesDeclareTheSkillsThatBelongToThem pins the mapping.
//
// A skill is what says what "done" means for a kind of task, so it belongs to
// the roles whose work that is. The implementer writes the code and the
// reviewer judges it, and both need the same vocabulary of a finished
// frontend. The orchestrator brings no skill: its knowledge
// comes from decisions with provenance, not from a bundle of instructions.
func TestBuiltinRolesDeclareTheSkillsThatBelongToThem(t *testing.T) {
	want := map[string][]string{
		"orchestrator": {},
		"implementer":  {"impeccable", "better-ui"},
		"reviewer":     {"impeccable", "better-ui"},
	}
	for _, role := range BuiltinRoles() {
		expected, ok := want[role.ID]
		if !ok {
			t.Errorf("the role %q is not in the mapping the test knows", role.ID)
			continue
		}
		if strings.Join(role.SkillIDs, ",") != strings.Join(expected, ",") {
			t.Errorf("the role %q declares %v, want %v", role.ID, role.SkillIDs, expected)
		}
	}
}

// TestBuiltinRolesDeclareSkillsThatExist pins that the skills a role brings
// are skills the catalog holds: a role that points at a skill nobody has is a
// role that breaks when it is published.
func TestBuiltinRolesDeclareSkillsThatExist(t *testing.T) {
	held := map[string]bool{}
	for _, skill := range BuiltinSkills() {
		held[skill.ID] = true
	}
	for _, role := range BuiltinRoles() {
		for _, id := range role.SkillIDs {
			if !held[id] {
				t.Errorf("the role %q brings the skill %q, which the catalog does not hold", role.ID, id)
			}
		}
	}
}

// TestSkillsOfRolesIsTheUnion pins what the installer publishes when the
// person chooses roles: the skills of those roles, without repeats.
//
// A skill that belongs to two roles is one skill. Publishing it twice would
// be two files with the same name in the same place.
func TestSkillsOfRolesIsTheUnion(t *testing.T) {
	roles := []AgentProfile{
		{ID: "implementer", Version: "1.0.0", SkillIDs: []string{"impeccable", "better-ui"}},
		{ID: "reviewer", Version: "1.0.0", SkillIDs: []string{"impeccable"}},
	}

	got := SkillsOfRoles(roles)
	want := []string{"impeccable", "better-ui"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("the skills of the roles are %v, want %v", got, want)
	}
}

// TestSkillsOfRolesOfNoRoleIsNothing pins that asking for the skills of no
// role asks for nothing: an empty answer, not an error.
func TestSkillsOfRolesOfNoRoleIsNothing(t *testing.T) {
	if got := SkillsOfRoles(nil); len(got) != 0 {
		t.Errorf("the skills of no role are %v, want none", got)
	}
}

// TestBuiltinRolesResolvedAllowlistExcludesDelegate verifies S5 at the
// resolved boundary: the allowlist must survive Resolve, so the materializer
// and the MCP server can enforce it. Checking the declared list only would
// pass even when no enforcement reads it.
func TestBuiltinRolesResolvedAllowlistExcludesDelegate(t *testing.T) {
	servers := []MCPServer{{ID: "pandorx", Version: "0.1.0", Transport: MCPTransportStdio, Command: []string{"pandorx", "mcp", "stdio"}}}
	skills := []Skill{{ID: "impeccable", Version: "1.0.0"}, {ID: "better-ui", Version: "1.0.0"}}
	for _, role := range BuiltinRoles() {
		if role.ID != "implementer" && role.ID != "reviewer" {
			continue
		}
		if containsString(role.MCPServerIDs, "pandorx") {
			t.Errorf("role %q must not declare the pandorx MCP server: Pandorx is CLI-only", role.ID)
		}
		resolved, err := role.Resolve(skills, servers)
		if err != nil {
			t.Fatalf("role %q: resolve: %v", role.ID, err)
		}
		for _, tool := range resolved.ToolAllowlist {
			if tool == "delegate" {
				t.Errorf("role %q resolved allowlist must not include delegate", role.ID)
			}
		}
		if !containsString(resolved.ToolAllowlist, "remember_knowledge") || !containsString(resolved.ToolAllowlist, "remember_project") {
			t.Errorf("role %q resolved allowlist must include remember_knowledge and remember_project, got %v", role.ID, resolved.ToolAllowlist)
		}
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
