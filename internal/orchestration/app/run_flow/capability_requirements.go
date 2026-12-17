package run_flow

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Capabilities a request may require from the resolved provider adapter.
const (
	ProviderCapabilityLiveOutput        = "live_output"
	ProviderCapabilitySessionContinuity = "session_continuity"
	ProviderCapabilityRecords           = "capability_records"
)

var knownProviderCapabilities = []string{
	ProviderCapabilityLiveOutput,
	ProviderCapabilitySessionContinuity,
	ProviderCapabilityRecords,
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
		if !slices.Contains(knownProviderCapabilities, name) {
			return nil, fmt.Errorf("unknown provider capability %q (known: %s)", name, strings.Join(knownProviderCapabilities, ", "))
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
	caps := CapabilitiesOf(p)
	supported := map[string]bool{
		ProviderCapabilityLiveOutput:        caps.LiveOutput,
		ProviderCapabilitySessionContinuity: caps.SessionContinuity,
		ProviderCapabilityRecords:           caps.CapabilityRecords,
	}
	var missing []string
	for _, name := range normalized {
		if !supported[name] {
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
