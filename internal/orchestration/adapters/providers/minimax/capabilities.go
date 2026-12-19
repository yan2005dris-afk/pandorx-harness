package minimax

import "github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"

var _ run_flow.ProviderCapabilityReporter = (*Provider)(nil)

func (*Provider) ProviderCapabilities() run_flow.ProviderCapabilitySet {
	// No CapabilityRecords: the HTTP API strategy cannot materialize the
	// resolved records into provider-readable configuration (ADR 0044 D6),
	// so a requirement over them fails with a typed error.
	return run_flow.ProviderCapabilitySet{}
}
