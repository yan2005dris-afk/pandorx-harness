package opencode

import "github.com/yan2005dris-afk/pandorx/internal/provider"

var _ provider.ProviderCapabilityReporter = (*Provider)(nil)

func (*Provider) ProviderCapabilities() provider.ProviderCapabilitySet {
	return provider.ProviderCapabilitySet{
		LiveOutput:        true,
		SessionContinuity: true,
		CapabilityRecords: true,
	}
}
