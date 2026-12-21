package capabilities

import (
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/config"
)

// TestAnAgentProfileRejectsAnUnknownExplanationLevel keeps a typo from
// reaching the agent as a silent role: an unknown level is a broken profile.
func TestAnAgentProfileRejectsAnUnknownExplanationLevel(t *testing.T) {
	profile := AgentProfile{ID: "reviewer", Version: "1.0.0", Explanation: "shout"}
	if err := profile.Validate(); err == nil {
		t.Fatal("a profile with an unknown explanation level is valid")
	}
}

// TestAnAgentProfileRejectsAnUnknownAudience keeps the audience honest: a
// role that does not know who it explains to cannot write its own prompt.
func TestAnAgentProfileRejectsAnUnknownAudience(t *testing.T) {
	profile := AgentProfile{ID: "reviewer", Version: "1.0.0", Audience: "robot"}
	if err := profile.Validate(); err == nil {
		t.Fatal("a profile with an unknown audience is valid")
	}
}

// TestAProfileWithoutAnExplanationUsesTheDefault keeps a profile written
// before the level existed working: an unset level falls back to the default
// instead of failing.
func TestAProfileWithoutAnExplanationUsesTheDefault(t *testing.T) {
	profile := AgentProfile{ID: "implementer", Version: "1.0.0"}
	if err := profile.Validate(); err != nil {
		t.Fatalf("a profile without an explanation is not valid: %v", err)
	}
	if got := profile.EffectiveExplanation(); got != config.DefaultExplanationLevel {
		t.Errorf("the effective level is %q, want the default %q", got, config.DefaultExplanationLevel)
	}
	if got := profile.EffectiveAudience(); got != config.DefaultAudience {
		t.Errorf("the effective audience is %q, want the default %q", got, config.DefaultAudience)
	}
}

// TestTheShippedRolesExplainToTheRightAudience pins the two audiences: the
// orchestrator talks to the person, and the implementer and the reviewer
// report to the orchestrator.
func TestTheShippedRolesExplainToTheRightAudience(t *testing.T) {
	want := map[string]config.Audience{
		"orchestrator": config.AudiencePerson,
		"implementer":  config.AudienceAgent,
		"reviewer":     config.AudienceAgent,
	}
	for _, role := range BuiltinRoles() {
		expected, ok := want[role.ID]
		if !ok {
			t.Errorf("the catalog holds an unexpected role %q", role.ID)
			continue
		}
		if role.Audience != expected {
			t.Errorf("role %q explains to %q, want %q", role.ID, role.Audience, expected)
		}
	}
}

// TestTheShippedRolesCarryAnExplanationLevel keeps every shipped role
// explicit about how much it explains: the seed is what the installation
// shows, so it cannot leave the level unset.
func TestTheShippedRolesCarryAnExplanationLevel(t *testing.T) {
	for _, role := range BuiltinRoles() {
		if role.Explanation == "" {
			t.Errorf("role %q carries no explanation level", role.ID)
			continue
		}
		if !role.Explanation.Valid() {
			t.Errorf("role %q carries the level %q, which is not on the scale", role.ID, role.Explanation)
		}
	}
}

// TestTheRolesThatReportToTheOrchestratorExplainInFull pins the depth of the
// report the orchestrator needs to decide: what was found, what failed and
// what was done.
func TestTheRolesThatReportToTheOrchestratorExplainInFull(t *testing.T) {
	for _, role := range BuiltinRoles() {
		if role.EffectiveAudience() != config.AudienceAgent {
			continue
		}
		if role.EffectiveExplanation() != config.ExplanationDetailed {
			t.Errorf("role %q reports with the level %q, want %q",
				role.ID, role.EffectiveExplanation(), config.ExplanationDetailed)
		}
	}
}
