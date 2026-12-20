package ollama

import "github.com/yan2005dris-afk/pandorx/internal/provider"

var _ provider.ProviderCapabilityReporter = (*Provider)(nil)

func (*Provider) ProviderCapabilities() provider.ProviderCapabilitySet {
	// No LiveOutput: neither the HTTP path (which asks for "stream": false)
	// nor the aider path writes req.LiveWriter.
	return provider.ProviderCapabilitySet{CapabilityRecords: true}
}
