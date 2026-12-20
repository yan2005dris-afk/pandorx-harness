package junie

import "github.com/yan2005dris-afk/pandorx/internal/provider"

var _ provider.ProviderCapabilityReporter = (*Provider)(nil)

// ProviderCapabilities reports the optional capabilities supported by the Junie CLI adapter.
func (*Provider) ProviderCapabilities() provider.ProviderCapabilitySet {
	return provider.ProviderCapabilitySet{
		LiveOutput:        true,
		SessionContinuity: true,
		CapabilityRecords: true,
	}
}
