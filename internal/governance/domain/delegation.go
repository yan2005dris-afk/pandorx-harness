package domain

import (
	"fmt"
	"strings"
)

// DelegationPolicy is the persisted authorization of the delegation.
//
// The absence of a policy is a decision too: nothing is authorized. The
// policy says whether the delegation may happen and where the decision came
// from, so a person can read back why their machine trusts an agent to
// delegate.
type DelegationPolicy struct {
	// Allowed is the decision: whether the delegation may happen.
	Allowed bool `yaml:"allowed" json:"allowed"`
	// Reason explains the decision in the words of the person who took it.
	Reason string `yaml:"reason,omitempty" json:"reason,omitempty"`
	// Source names where the decision came from: the instructions of the
	// project, the profile, or an explicit request.
	Source string `yaml:"source,omitempty" json:"source,omitempty"`
	// AutoReview authorizes skipping the human review checkpoint. It is a
	// machine decision: the project policy can restrict the delegation but
	// it cannot lift the checkpoint.
	AutoReview bool `yaml:"auto_review,omitempty" json:"auto_review,omitempty"`
}

// Validate enforces the shape of a policy.
func (p DelegationPolicy) Validate() error {
	if strings.TrimSpace(p.Reason) != p.Reason {
		return fmt.Errorf("delegation policy: the reason has surrounding whitespace")
	}
	if strings.TrimSpace(p.Source) != p.Source {
		return fmt.Errorf("delegation policy: the source has surrounding whitespace")
	}
	return nil
}

// DelegationScope names the layer a decision comes from.
type DelegationScope string

const (
	// ScopeGlobal is the machine: the trust of the machine, which applies to
	// every project of it.
	ScopeGlobal DelegationScope = "global"
	// ScopeProject is one project.
	ScopeProject DelegationScope = "project"
)

// DelegationDecision is the effective authorization and where it came from.
type DelegationDecision struct {
	// Allowed is the effective decision.
	Allowed bool `json:"allowed"`
	// Scope names the layer the decision came from, empty when nothing
	// authorized the delegation.
	Scope DelegationScope `json:"scope,omitempty"`
	// Reason explains the decision in the words of the person who took it.
	Reason string `json:"reason,omitempty"`
	// Source names where the decision came from.
	Source string `json:"source,omitempty"`
	// AutoReview reports whether the machine explicitly authorized skipping
	// the human review checkpoint. Only the machine policy can grant it.
	AutoReview bool `json:"auto_review,omitempty"`
}

// EffectiveDelegation merges the machine policy with the policy of the
// project.
//
// A refusal wins. The machine policy is the trust of the machine, and a
// project cannot lift it: the delegation runs code, and the machine decides
// what it is willing to delegate. A project refusal also wins over a machine
// allowance, because the project is the more specific scope.
//
// A project policy never authorizes on its own: it can only restrict the
// trust the machine already granted, never create it. A repository that
// versions .pandorx/delegation.json cannot authorize the delegation of the
// machine by itself.
//
// An absent policy authorizes nothing. The delegation is denied until someone
// says otherwise.
func EffectiveDelegation(machine, project *DelegationPolicy) DelegationDecision {
	switch {
	case machine != nil && !machine.Allowed:
		return DelegationDecision{Allowed: false, Scope: ScopeGlobal, Reason: machine.Reason, Source: machine.Source}
	case project != nil && !project.Allowed:
		return DelegationDecision{Allowed: false, Scope: ScopeProject, Reason: project.Reason, Source: project.Source}
	case machine != nil && project != nil:
		return DelegationDecision{Allowed: true, Scope: ScopeProject, Reason: project.Reason, Source: project.Source, AutoReview: machine.AutoReview}
	case machine != nil:
		return DelegationDecision{Allowed: true, Scope: ScopeGlobal, Reason: machine.Reason, Source: machine.Source, AutoReview: machine.AutoReview}
	default:
		// Only the project said something: it does not authorize.
		return DelegationDecision{}
	}
}
