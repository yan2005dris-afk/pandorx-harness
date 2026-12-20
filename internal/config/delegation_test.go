package config

import (
	"testing"
)

func TestEffectiveDelegationDeniesWithoutAnyPolicy(t *testing.T) {
	decision := EffectiveDelegation(nil, nil)
	if decision.Allowed {
		t.Error("the delegation is allowed without any policy, want denied")
	}
	if decision.Scope != "" {
		t.Errorf("the decision comes from %q, want no scope", decision.Scope)
	}
}

func TestEffectiveDelegationMergesTheScopes(t *testing.T) {
	allowed := &DelegationPolicy{Allowed: true, Reason: "trusted", Source: "the profile"}
	denied := &DelegationPolicy{Allowed: false, Reason: "not trusted"}

	cases := []struct {
		name        string
		machine     *DelegationPolicy
		project     *DelegationPolicy
		wantAllowed bool
		wantScope   DelegationScope
	}{
		{"the machine allows it and the project says nothing", allowed, nil, true, ScopeGlobal},
		// A project policy restricts the machine trust; it never creates it.
		{"the project allows it and the machine says nothing", nil, allowed, false, ""},
		{"the project allows it over the machine", allowed, allowed, true, ScopeProject},
		{"the project refuses it over the machine", allowed, denied, false, ScopeProject},
		{"the machine refuses it and the project says nothing", denied, nil, false, ScopeGlobal},
		{"the machine refuses it over the project", denied, allowed, false, ScopeGlobal},
		// When both refuse it, the refusal of the machine is the one that
		// binds, so that is the scope the decision names.
		{"both refuse it", denied, denied, false, ScopeGlobal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			decision := EffectiveDelegation(tc.machine, tc.project)
			if decision.Allowed != tc.wantAllowed {
				t.Errorf("allowed = %v, want %v", decision.Allowed, tc.wantAllowed)
			}
			if decision.Scope != tc.wantScope {
				t.Errorf("scope = %q, want %q", decision.Scope, tc.wantScope)
			}
		})
	}
}

func TestADelegationPolicyValidatesItsShape(t *testing.T) {
	policy := DelegationPolicy{Allowed: true, Reason: "because", Source: "the instructions of the project"}
	if err := policy.Validate(); err != nil {
		t.Errorf("the policy is not valid: %v", err)
	}
	policy.Reason = " because "
	if err := policy.Validate(); err == nil {
		t.Error("expected the whitespace around the reason to be refused")
	}
}

// TestAutoReviewIsAMachineDecision covers the checkpoint: only the machine
// policy can authorize skipping the human review, and a project policy never
// grants it.
func TestAutoReviewIsAMachineDecision(t *testing.T) {
	machineAuto := &DelegationPolicy{Allowed: true, AutoReview: true}
	projectAuto := &DelegationPolicy{Allowed: true, AutoReview: true}

	if decision := EffectiveDelegation(nil, projectAuto); decision.Allowed || decision.AutoReview {
		t.Errorf("a project policy alone authorized auto-review: %+v", decision)
	}
	if decision := EffectiveDelegation(machineAuto, nil); !decision.Allowed || !decision.AutoReview {
		t.Errorf("the machine decision did not authorize auto-review: %+v", decision)
	}
	if decision := EffectiveDelegation(&DelegationPolicy{Allowed: true}, projectAuto); decision.AutoReview {
		t.Errorf("the project lifted the checkpoint: %+v", decision)
	}
	if decision := EffectiveDelegation(machineAuto, &DelegationPolicy{Allowed: false}); decision.Allowed || decision.AutoReview {
		t.Errorf("a project refusal did not win: %+v", decision)
	}
}
