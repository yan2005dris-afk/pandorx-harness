package ollama

import "github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"

var _ run_flow.ProviderCapabilityReporter = (*Provider)(nil)

func (*Provider) ProviderCapabilities() run_flow.ProviderCapabilitySet {
	// No LiveOutput: neither the HTTP path (which asks for "stream": false)
	// nor the aider path writes req.LiveWriter.
	return run_flow.ProviderCapabilitySet{CapabilityRecords: true}
}
