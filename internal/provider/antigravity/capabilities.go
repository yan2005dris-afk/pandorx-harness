package antigravity

import "github.com/yan2005dris-afk/pandorx/internal/provider"

var _ provider.ProviderCapabilityReporter = (*Provider)(nil)

func (*Provider) ProviderCapabilities() provider.ProviderCapabilitySet {
	return provider.ProviderCapabilitySet{
		LiveOutput: true,
		// Complete passes --conversation when the request carries a session
		// id and answers SessionResumed, so the adapter continues an
		// existing agy conversation.
		SessionContinuity: true,
		CapabilityRecords: true,
	}
}
