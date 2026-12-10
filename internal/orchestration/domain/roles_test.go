package domain_test

import (
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// TestTheShippedRolesAreTheRolesAFlowStepMayDeclare ties the catalog of roles
// to the state machine. The identifiers the catalog ships are the roles a
// flow step may declare, and a flow that declares every one of them is valid.
func TestTheShippedRolesAreTheRolesAFlowStepMayDeclare(t *testing.T) {
	roles := governance.BuiltinRoles()
	if len(roles) == 0 {
		t.Fatal("the catalog ships no role")
	}

	steps := make([]orchestration.StepSpec, 0, len(roles))
	for _, role := range roles {
		step := orchestration.StepSpec{
			Name:           role.ID,
			Role:           role.ID,
			ProviderRef:    "main",
			PromptTemplate: "do the work of " + role.ID,
		}
		if role.ID == "reviewer" {
			step.Lenses = []string{string(orchestration.LensSpecsContract)}
		}
		steps = append(steps, step)
	}

	spec := orchestration.FlowSpec{
		Name:      "roles",
		Providers: []orchestration.ProviderRef{{Name: "main", Provider: "claude", Model: "a-model"}},
		Steps:     steps,
	}
	if err := spec.Validate(); err != nil {
		t.Fatalf("a flow that declares the shipped roles is not valid: %v", err)
	}
}
