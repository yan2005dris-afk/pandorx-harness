package domain

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

// DelegationLimitsConfig is the `delegation` section of the shared
// configuration: the caps of the nested delegation tree. It lives in the
// machine or workspace configuration file, never in a per-process flag, so
// every worker of a workspace database applies the same durable limits.
//
// Zero values mean "not configured in this layer", exactly as in the
// `scheduling` section: a field at 0 is filled by the defaults, and a layer
// cannot reset a scalar to zero once a lower layer set it. There is no
// "unlimited": a positive value is the cap, and raising a limit means setting
// a larger positive value. A tighter cap of descendants simply binds before
// the cap of children, so the effective children per Job is the smaller of
// the two.
type DelegationLimitsConfig struct {
	// MaxDepth is the maximum number of batch edges below the root; the root
	// orchestrator is depth 0. 1 preserves today's leaf behavior: raising it
	// does not enable nested proposals by itself, because the leaf-role rule
	// (A17) still applies.
	MaxDepth int `json:"max_depth,omitempty"`
	// MaxChildrenPerJob is the maximum number of units in one approved
	// proposal.
	MaxChildrenPerJob int `json:"max_children_per_job,omitempty"`
	// MaxDescendantsTotal is the maximum whole subtree below one Job across
	// all of its batches.
	MaxDescendantsTotal int `json:"max_descendants_total,omitempty"`
}

// DefaultDelegationLimitsConfig returns the conservative defaults: one level
// of delegation, eight units per proposal and sixteen descendants per Job.
// Observed proposals are one unit and a full batch of eight leaves headroom;
// sixteen descendants is twice a full batch and bounds a subtree even if the
// depth is raised later. A project that legitimately needs more raises the
// configuration with an explicit positive value.
func DefaultDelegationLimitsConfig() DelegationLimitsConfig {
	return DelegationLimitsConfig{
		MaxDepth:            1,
		MaxChildrenPerJob:   8,
		MaxDescendantsTotal: 16,
	}
}

// IsZero reports whether the section was not configured at all.
func (d DelegationLimitsConfig) IsZero() bool {
	return d == DelegationLimitsConfig{}
}

// Merge layers override over d. A field replaces the base value only when the
// override sets it: a zero means "not configured in this layer" and never
// resets a value a lower layer set.
func (d DelegationLimitsConfig) Merge(override DelegationLimitsConfig) DelegationLimitsConfig {
	out := d
	if override.MaxDepth != 0 {
		out.MaxDepth = override.MaxDepth
	}
	if override.MaxChildrenPerJob != 0 {
		out.MaxChildrenPerJob = override.MaxChildrenPerJob
	}
	if override.MaxDescendantsTotal != 0 {
		out.MaxDescendantsTotal = override.MaxDescendantsTotal
	}
	return out
}

// Validate rejects values the tree cannot honor. It runs on the resolved
// section, so a higher layer may override an invalid lower one. Zero is
// accepted because it means "not configured": the defaults fill it at
// resolution time. Negatives are invalid in every layer, and there is no
// sentinel for "unlimited".
func (d DelegationLimitsConfig) Validate() error {
	if d.MaxDepth < 0 {
		return fmt.Errorf("delegation max_depth %d is negative", d.MaxDepth)
	}
	if d.MaxChildrenPerJob < 0 {
		return fmt.Errorf("delegation max_children_per_job %d is negative", d.MaxChildrenPerJob)
	}
	if d.MaxDescendantsTotal < 0 {
		return fmt.Errorf("delegation max_descendants_total %d is negative", d.MaxDescendantsTotal)
	}
	return nil
}

// JSON returns the canonical section payload.
func (d DelegationLimitsConfig) JSON() string {
	data, err := json.Marshal(d)
	if err != nil {
		return "{}"
	}
	return string(data)
}

// Fingerprint returns a stable hash of the section for the worker log.
func (d DelegationLimitsConfig) Fingerprint() string {
	sum := sha256.Sum256([]byte(d.JSON()))
	return fmt.Sprintf("sha256:%x", sum[:])
}

// Configuration layers reported with the resolved section.
const (
	DelegationSourceDefault   = "default"
	DelegationSourceMachine   = "machine"
	DelegationSourceWorkspace = "workspace"
)

// ResolveDelegationLimitsConfig applies the layers in increasing precedence -
// defaults, machine, workspace - and validates the result. The source names
// the highest layer that set a value, for the worker log.
func ResolveDelegationLimitsConfig(machine, workspace *DelegationLimitsConfig) (DelegationLimitsConfig, string, error) {
	effective := DefaultDelegationLimitsConfig()
	source := DelegationSourceDefault
	if machine != nil && !machine.IsZero() {
		effective = effective.Merge(*machine)
		source = DelegationSourceMachine
	}
	if workspace != nil && !workspace.IsZero() {
		effective = effective.Merge(*workspace)
		source = DelegationSourceWorkspace
	}
	if err := effective.Validate(); err != nil {
		return DelegationLimitsConfig{}, "", err
	}
	return effective, source, nil
}
