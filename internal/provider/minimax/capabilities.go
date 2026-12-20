package minimax

import "github.com/yan2005dris-afk/pandorx/internal/provider"

var _ provider.ProviderCapabilityReporter = (*Provider)(nil)

func (*Provider) ProviderCapabilities() provider.ProviderCapabilitySet {
	// No CapabilityRecords: the HTTP API strategy cannot materialize the
	// resolved records into provider-readable configuration (ADR 0044 D6),
	// so a requirement over them fails with a typed error.
	return provider.ProviderCapabilitySet{}
}
