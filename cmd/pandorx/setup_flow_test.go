package main

import (
	"strings"
	"testing"
)

// TestTheFlowGivesEachRoleItsOwnModel proves that one provider can run a
// different model per role.
//
// The person may have a single provider —Antigravity, which carries its own
// session and asks for no API key— and still want Argon for the orchestrator
// and Flash for the implementer. Each role carries its own id, and the
// runtime is the same for all of them.
func TestTheFlowGivesEachRoleItsOwnModel(t *testing.T) {
	roles := []struct{ role, model string }{
		{"orchestrator", "gemini-4-argon-high"},
		{"planner", "gemini-4-argon-medium"},
		{"implementer", "gemini-3.8-flash-medium"},
		{"reviewer", "claude-opus-5-5-low"},
	}
	providers := map[string]string{}
	for _, item := range roles {
		providers[item.role] = "antigravity"
	}

	spec := pddFlowSpec(roles, providers)
	if err := spec.Validate(); err != nil {
		t.Fatalf("the spec is not valid: %v", err)
	}
	if len(spec.Providers) != len(roles) {
		t.Fatalf("the spec holds %d providers, want %d", len(spec.Providers), len(roles))
	}
	for _, ref := range spec.Providers {
		want := ""
		for _, item := range roles {
			if item.role == ref.Name {
				want = item.model
			}
		}
		if want == "" {
			t.Errorf("the spec holds a provider %q that is not a role", ref.Name)
			continue
		}
		if ref.Model != want {
			t.Errorf("the role %q runs %q, want %q", ref.Name, ref.Model, want)
		}
		if ref.Provider != "antigravity" {
			t.Errorf("the role %q runs on %q, want antigravity", ref.Name, ref.Provider)
		}
	}
}

func TestPDDFlowSpecIncludesProjectProfileInPlannerPrompt(t *testing.T) {
	roles := []struct{ role, model string }{
		{"orchestrator", "gemini-4-argon-high"},
		{"planner", "gemini-4-argon-medium"},
		{"implementer", "gemini-3.8-flash-medium"},
		{"reviewer", "claude-opus-5-5-low"},
	}
	providers := map[string]string{
		"orchestrator": "antigravity",
		"planner":      "antigravity",
		"implementer":  "antigravity",
		"reviewer":     "antigravity",
	}

	spec := pddFlowSpec(roles, providers)
	var planStep *struct {
		found  bool
		prompt string
	}
	for _, step := range spec.Steps {
		if step.Name == "plan" {
			planStep = &struct {
				found  bool
				prompt string
			}{found: true, prompt: step.PromptTemplate}
			break
		}
	}
	if planStep == nil || !planStep.found {
		t.Fatal("step 'plan' not found in pddFlowSpec")
	}
	want := "Project context: {{project_profile}}"
	if !strings.Contains(planStep.prompt, want) {
		t.Fatalf("planner prompt template does not contain %q:\n%s", want, planStep.prompt)
	}
}
