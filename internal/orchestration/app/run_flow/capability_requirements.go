package run_flow

import (
	"fmt"
	"sort"
	"strings"
)

// Capabilities a request may require from the resolved provider adapter.
const (
	ProviderCapabilityLiveOutput        = "live_output"
	ProviderCapabilitySessionContinuity = "session_continuity"
	ProviderCapabilityRecords           = "capability_records"
	ProviderCapabilityWorkspaceReading  = "workspace_reading"
)

// capabilityDescriptor is one row of the closed capability vocabulary: the
// name a request may require and how it is read from an adapter's declaration.
//
// The table is the only list of capabilities. Normalization, validation,
// documentation and tests derive from it, so adding a row (with a field of
// ProviderCapabilitySet when the behavior is optional) extends the vocabulary
// without touching a consumer.
type capabilityDescriptor struct {
	name     string
	declared func(ProviderCapabilitySet) bool
}

var capabilityDescriptors = []capabilityDescriptor{
	{name: ProviderCapabilityLiveOutput, declared: func(set ProviderCapabilitySet) bool { return set.LiveOutput }},
	{name: ProviderCapabilitySessionContinuity, declared: func(set ProviderCapabilitySet) bool { return set.SessionContinuity }},
	{name: ProviderCapabilityRecords, declared: func(set ProviderCapabilitySet) bool { return set.CapabilityRecords }},
	{name: ProviderCapabilityWorkspaceReading, declared: func(set ProviderCapabilitySet) bool { return set.WorkspaceReading }},
}

// capabilityDescriptorFor returns the row of a capability name. A name the
// table does not hold is not a capability, not even an unknown one.
func capabilityDescriptorFor(name string) (capabilityDescriptor, bool) {
	for _, descriptor := range capabilityDescriptors {
		if descriptor.name == name {
			return descriptor, true
		}
	}
	return capabilityDescriptor{}, false
}

// KnownProviderCapabilities returns the closed vocabulary in table order.
func KnownProviderCapabilities() []string {
	names := make([]string, 0, len(capabilityDescriptors))
	for _, descriptor := range capabilityDescriptors {
		names = append(names, descriptor.name)
	}
	return names
}

// DeclaredCapabilities reports, for every capability of the closed vocabulary,
// whether the adapter declares it. It is the single reading of the set: a
// consumer asks by name instead of repeating the field-to-name map.
func DeclaredCapabilities(p Provider) map[string]bool {
	set := CapabilitiesOf(p)
	out := make(map[string]bool, len(capabilityDescriptors))
	for _, descriptor := range capabilityDescriptors {
		out[descriptor.name] = descriptor.declared(set)
	}
	return out
}

// NormalizeRequiredCapabilities deduplicates and sorts, rejecting unknown names.
func NormalizeRequiredCapabilities(values []string) ([]string, error) {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		name := strings.TrimSpace(value)
		if name == "" {
			continue
		}
		if _, known := capabilityDescriptorFor(name); !known {
			return nil, fmt.Errorf("unknown provider capability %q (known: %s)", name, strings.Join(KnownProviderCapabilities(), ", "))
		}
		if _, duplicate := seen[name]; !duplicate {
			seen[name] = struct{}{}
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// CapabilityUnavailableError names the provider and missing capabilities.
type CapabilityUnavailableError struct {
	Provider string
	Missing  []string
}

func (e *CapabilityUnavailableError) Error() string {
	return fmt.Sprintf("%s: provider %q does not support %s",
		ProviderCapabilityUnavailable, e.Provider, strings.Join(e.Missing, ", "))
}

// Code is the sanitized result code the worker persists.
func (e *CapabilityUnavailableError) Code() string { return ProviderCapabilityUnavailable }

// ValidateRequiredCapabilities checks the required capabilities against the
// adapter that will run the step. The caller runs it before enqueueing and
// again before executing; without fallback there is nothing to substitute.
func ValidateRequiredCapabilities(p Provider, required []string) error {
	normalized, err := NormalizeRequiredCapabilities(required)
	if err != nil || len(normalized) == 0 {
		return err
	}
	declared := DeclaredCapabilities(p)
	var missing []string
	for _, name := range normalized {
		if !declared[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		name := ""
		if p != nil {
			name = p.Name()
		}
		return &CapabilityUnavailableError{Provider: name, Missing: missing}
	}
	return nil
}
