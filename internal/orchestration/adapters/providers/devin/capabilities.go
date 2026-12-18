package devin

import "github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"

var (
	_ run_flow.ProviderCapabilityReporter = (*Provider)(nil)
	_ run_flow.WorkspaceReader            = (*Provider)(nil)
)

// ProviderCapabilities reports the optional behavior of the Devin CLI
// adapter: live output through the job log, session continuity, capability
// records and workspace reading.
func (*Provider) ProviderCapabilities() run_flow.ProviderCapabilitySet {
	return run_flow.ProviderCapabilitySet{
		LiveOutput:        true,
		SessionContinuity: true,
		CapabilityRecords: true,
	}
}
