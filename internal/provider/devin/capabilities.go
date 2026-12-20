package devin

import "github.com/yan2005dris-afk/pandorx/internal/provider"

var (
	_ provider.ProviderCapabilityReporter = (*Provider)(nil)
	_ provider.WorkspaceReader            = (*Provider)(nil)
)

// ProviderCapabilities reports the optional behavior of the Devin CLI
// adapter: live output through the job log, session continuity, capability
// records and workspace reading.
func (*Provider) ProviderCapabilities() provider.ProviderCapabilitySet {
	return provider.ProviderCapabilitySet{
		LiveOutput:        true,
		SessionContinuity: true,
		CapabilityRecords: true,
	}
}
