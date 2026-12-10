package domain

// CLIBinaryFor maps a provider id to the system CLI binary whose presence on
// PATH means the provider can run in local CLI mode (free, no API key).
//
// It is derived from the Provider registry (provider_registry.go), which is
// the single source of truth: a map written beside the registry could name a
// binary that the registry does not describe, and the two would disagree
// without anything failing.
var CLIBinaryFor = CLIBinaryMap()

// EffectiveMode decides the transport of a provider according to S1:
// the saved mode if valid and available; otherwise cli when the provider
// binary is installed; otherwise api.
func EffectiveMode(saved string, hasCLI bool, available []string) string {
	if saved != "" {
		for _, m := range available {
			if m == saved {
				return saved
			}
		}
	}
	if hasCLI {
		return "cli"
	}
	return "api"
}
