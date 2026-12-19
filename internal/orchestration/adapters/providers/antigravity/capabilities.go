package antigravity

import "github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"

var _ run_flow.ProviderCapabilityReporter = (*Provider)(nil)

func (*Provider) ProviderCapabilities() run_flow.ProviderCapabilitySet {
	return run_flow.ProviderCapabilitySet{
		LiveOutput: true,
		// Complete passes --conversation when the request carries a session
		// id and answers SessionResumed, so the adapter continues an
		// existing agy conversation.
		SessionContinuity: true,
		CapabilityRecords: true,
	}
}
