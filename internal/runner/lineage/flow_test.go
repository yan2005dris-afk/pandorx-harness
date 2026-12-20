package lineage

import (
	"strings"
	"testing"
)

const validFlowYAML = `
name: claude-flow
description: MVP flow with 4 lens on a single reviewer step
providers:
  - name: opus
    provider: claude
    model: opus-4
  - name: sonnet
    provider: claude
    model: sonnet-4
  - name: haiku
    provider: claude
    model: haiku-4
steps:
  - name: plan
    role: orchestrator
    provider_ref: opus
    prompt_template: "{{task}}"
  - name: code
    role: implementer
    provider_ref: sonnet
    prompt_template: "Implement: {{previous_output}}"
  - name: review
    role: reviewer
    provider_ref: haiku
    prompt_template: "Review: {{previous_output}}"
    lenses:
      - specs-contract
      - reuse-cohesion
      - complexity-clarity
      - security-resilience
`

func TestFlowSpecValidateOK(t *testing.T) {
	spec, err := ParseFlowSpec([]byte(validFlowYAML))
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if spec.Name != "claude-flow" {
		t.Fatalf("name = %q", spec.Name)
	}
	lenses := spec.ResolvedLenses()
	if len(lenses) != 4 {
		t.Fatalf("expected 4 resolved lenses, got %d", len(lenses))
	}
}

func TestFlowSpecAllowsPlannerOnlyBetweenOrchestratorAndImplementer(t *testing.T) {
	tests := []struct {
		name  string
		roles []string
		want  string
	}{
		{name: "legacy flow remains valid", roles: []string{"orchestrator", "implementer", "reviewer"}},
		{name: "PDD flow", roles: []string{"orchestrator", "planner", "implementer", "reviewer"}},
		{name: "planner before orchestrator", roles: []string{"planner", "orchestrator", "implementer", "reviewer"}, want: "must follow orchestrator"},
		{name: "planner after implementer", roles: []string{"orchestrator", "implementer", "planner", "reviewer"}, want: "must precede implementer"},
		{name: "duplicate planner", roles: []string{"orchestrator", "planner", "planner", "implementer", "reviewer"}, want: "at most one planner"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			steps := make([]StepSpec, 0, len(tt.roles))
			for i, role := range tt.roles {
				step := StepSpec{Name: role + string(rune('a'+i)), Role: role, ProviderRef: "main", PromptTemplate: "do {{task}}"}
				if role == "reviewer" {
					step.Lenses = []string{string(LensSpecsContract)}
				}
				steps = append(steps, step)
			}
			spec := FlowSpec{
				Name:      "planner-order",
				Providers: []ProviderRef{{Name: "main", Provider: "claude", Model: "model"}},
				Steps:     steps,
			}
			err := spec.Validate()
			if tt.want == "" {
				if err != nil {
					t.Fatalf("Validate: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Validate error = %v, want containing %q", err, tt.want)
			}
		})
	}
}

func TestFlowSpecRejectsReviewerWithoutLenses(t *testing.T) {
	bad := strings.Replace(validFlowYAML,
		"    lenses:\n      - specs-contract\n      - reuse-cohesion\n      - complexity-clarity\n      - security-resilience",
		"", 1)
	if _, err := ParseFlowSpec([]byte(bad)); err == nil ||
		!strings.Contains(err.Error(), "at least one lens") {
		t.Fatalf("expected lens error, got %v", err)
	}
}

func TestFlowSpecRejectsUnknownLens(t *testing.T) {
	bad := strings.Replace(validFlowYAML, "specs-contract", "review-security", 1)
	if _, err := ParseFlowSpec([]byte(bad)); err == nil ||
		!strings.Contains(err.Error(), "unknown lens") {
		t.Fatalf("expected unknown lens error, got %v", err)
	}
}

func TestFlowSpecRejectsTwoOrchestrators(t *testing.T) {
	bad := `
name: bad
providers:
  - name: a
    provider: claude
    model: m
steps:
  - name: p1
    role: orchestrator
    provider_ref: a
    prompt_template: "x"
  - name: p2
    role: orchestrator
    provider_ref: a
    prompt_template: "y"
  - name: i
    role: implementer
    provider_ref: a
    prompt_template: "z"
  - name: r
    role: reviewer
    provider_ref: a
    prompt_template: "w"
    lenses: [specs-contract]
`
	if _, err := ParseFlowSpec([]byte(bad)); err == nil ||
		!strings.Contains(err.Error(), "exactly one orchestrator") {
		t.Fatalf("expected orchestrator error, got %v", err)
	}
}

func TestFlowSpecRejectsMissingImplementer(t *testing.T) {
	bad := `
name: bad
providers:
  - name: a
    provider: claude
    model: m
steps:
  - name: p1
    role: orchestrator
    provider_ref: a
    prompt_template: "x"
  - name: r
    role: reviewer
    provider_ref: a
    prompt_template: "w"
    lenses: [specs-contract]
`
	// The reviewer-before-implementer check fires first because the spec
	// declares a reviewer without a preceding implementer; that is the
	// same invariant as "missing implementer" expressed from the reviewer's
	// point of view. Both messages are acceptable.
	if _, err := ParseFlowSpec([]byte(bad)); err == nil ||
		!(strings.Contains(err.Error(), "at least one implementer") ||
			strings.Contains(err.Error(), "before any implementer")) {
		t.Fatalf("expected implementer/order error, got %v", err)
	}
}

func TestFlowSpecRejectsReviewerBeforeImplementer(t *testing.T) {
	// reviewer appears before implementer in declaration order
	bad := `
name: bad
providers:
  - name: a
    provider: claude
    model: m
steps:
  - name: p1
    role: orchestrator
    provider_ref: a
    prompt_template: "x"
  - name: r
    role: reviewer
    provider_ref: a
    prompt_template: "w"
    lenses: [specs-contract]
  - name: i
    role: implementer
    provider_ref: a
    prompt_template: "z"
`
	if _, err := ParseFlowSpec([]byte(bad)); err == nil ||
		!strings.Contains(err.Error(), "before any implementer") {
		t.Fatalf("expected order error, got %v", err)
	}
}

func TestFlowSpecRejectsLensDeclaredByMultipleReviewers(t *testing.T) {
	bad := `
name: bad
providers:
  - name: a
    provider: claude
    model: m
steps:
  - name: p1
    role: orchestrator
    provider_ref: a
    prompt_template: "x"
  - name: i
    role: implementer
    provider_ref: a
    prompt_template: "z"
  - name: r1
    role: reviewer
    provider_ref: a
    prompt_template: "w"
    lenses: [specs-contract]
  - name: r2
    role: reviewer
    provider_ref: a
    prompt_template: "w2"
    lenses: [specs-contract]
`
	if _, err := ParseFlowSpec([]byte(bad)); err == nil ||
		!strings.Contains(err.Error(), "more than one reviewer step") {
		t.Fatalf("expected duplicate-lens error, got %v", err)
	}
}

func TestResolvedLensesDeterministic(t *testing.T) {
	spec, err := ParseFlowSpec([]byte(validFlowYAML))
	if err != nil {
		t.Fatal(err)
	}
	a := spec.ResolvedLenses()
	b := spec.ResolvedLenses()
	if len(a) != len(b) {
		t.Fatal("length drift")
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("order drift at %d", i)
		}
	}
}

func TestFlowSpecBudgetValidation(t *testing.T) {
	tests := []struct {
		name    string
		yamlAdd string
		wantErr string
	}{
		{
			name:    "positive max_tokens and max_cost_usd valid",
			yamlAdd: "\nmax_tokens: 5000\nmax_cost_usd: 0.5\n",
		},
		{
			name:    "negative max_tokens rejected",
			yamlAdd: "\nmax_tokens: -1\n",
			wantErr: "max_tokens",
		},
		{
			name:    "negative max_cost_usd rejected",
			yamlAdd: "\nmax_cost_usd: -0.01\n",
			wantErr: "max_cost_usd",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec, err := ParseFlowSpec([]byte(validFlowYAML + tt.yamlAdd))
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ParseFlowSpec unexpected error: %v", err)
				}
				if spec.MaxTokens != 5000 || spec.MaxCostUSD != 0.5 {
					t.Fatalf("budgets = (%d, %v), want (5000, 0.5)", spec.MaxTokens, spec.MaxCostUSD)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ParseFlowSpec error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}
