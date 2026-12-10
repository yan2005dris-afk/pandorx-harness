package opencode

import "github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"

var _ run_flow.ProviderCapabilityReporter = (*Provider)(nil)

func (*Provider) ProviderCapabilities() run_flow.ProviderCapabilitySet {
	return run_flow.ProviderCapabilitySet{
		LiveOutput:        true,
		SessionContinuity: true,
		CapabilityRecords: true,
	}
}
