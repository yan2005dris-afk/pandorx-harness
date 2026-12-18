package domain

// ProviderDescriptor describes one provider once: its id, its display name, the system CLI
// binary whose presence on PATH means it can run in local CLI mode, whether it can run in API
// mode, whether it takes a credential, and whether it offers more than one transport.
type ProviderDescriptor struct {
	ID              string
	DisplayName     string
	CLIBinary       string // system CLI binary name (empty if none means CLI mode unavailable)
	CanRunAPI       bool
	TakesCredential bool
	HasTransportAlt bool // whether the provider offers both CLI and API transports

	// HasCredentialKey reports whether the machine may hold a credential for
	// this provider. It is not the same as TakesCredential: Ollama runs
	// locally without a key, and the credentials screen still offers it.
	HasCredentialKey bool

	// HasFlowAdapter is true when this provider has a run_flow adapter and can
	// execute flows. It is false for providers that are selectable in the model
	// catalog but whose adapter is not yet implemented (e.g. openai).
	HasFlowAdapter bool
}

// providerOrder is the canonical iteration order of the registry. It drives
// AllProviders, AllProviderIDs, and the alias-prefix list that the CLI derives
// from it, so the order is the documented one.
var providerOrder = []string{
	ProviderClaude,
	ProviderGemini,
	ProviderMiniMax,
	ProviderCodex,
	ProviderAntigravity,
	ProviderMCode,
	ProviderOpenCode,
	ProviderJunie,
	ProviderDevin,
	ProviderOllama,
	ProviderOpenAI,
}

// registry holds the known provider descriptors. It is the single source of truth:
// CLIBinaryFor, the supported-provider check of Config.AddCustomModel, and the
// transport-alternative check derive from it.
var registry = map[string]ProviderDescriptor{
	ProviderClaude: {
		ID:               ProviderClaude,
		DisplayName:      "Anthropic Claude",
		CLIBinary:        "claude",
		CanRunAPI:        true,
		TakesCredential:  true,
		HasTransportAlt:  true,
		HasCredentialKey: true,
		HasFlowAdapter:   true,
	},
	ProviderGemini: {
		ID:               ProviderGemini,
		DisplayName:      "Google Gemini (Google AI Studio)",
		CLIBinary:        "agy",
		CanRunAPI:        true,
		TakesCredential:  true,
		HasTransportAlt:  true,
		HasCredentialKey: true,
		HasFlowAdapter:   true,
	},
	ProviderOpenAI: {
		ID:               ProviderOpenAI,
		DisplayName:      "OpenAI (GPT-4o, GPT-4o-mini)",
		CLIBinary:        "codex",
		CanRunAPI:        true,
		TakesCredential:  true,
		HasTransportAlt:  false,
		HasCredentialKey: true,
		HasFlowAdapter:   false, // selectable in the model catalog; run_flow adapter not yet implemented
	},
	ProviderMiniMax: {
		ID:               ProviderMiniMax,
		DisplayName:      "MiniMax (Text-01, abab6.5s)",
		CLIBinary:        "mcode",
		CanRunAPI:        true,
		TakesCredential:  true,
		HasTransportAlt:  true,
		HasCredentialKey: true,
		HasFlowAdapter:   true,
	},
	ProviderMCode: {
		ID:              ProviderMCode,
		DisplayName:     "MiniMax Code",
		CLIBinary:       "",
		CanRunAPI:       false,
		HasTransportAlt: false,
		HasFlowAdapter:  true,
	},
	ProviderAntigravity: {
		ID:              ProviderAntigravity,
		DisplayName:     "Antigravity (Gemini CLI)",
		CLIBinary:       "agy",
		CanRunAPI:       false,
		HasTransportAlt: false,
		HasFlowAdapter:  true,
	},
	ProviderCodex: {
		ID:              ProviderCodex,
		DisplayName:     "OpenAI Codex",
		CLIBinary:       "",
		CanRunAPI:       false,
		HasTransportAlt: false,
		HasFlowAdapter:  true,
	},
	ProviderOpenCode: {
		ID:               ProviderOpenCode,
		DisplayName:      "OpenCode (Zen CLI Gratis / API Key)",
		CLIBinary:        "opencode",
		CanRunAPI:        true,
		TakesCredential:  true,
		HasTransportAlt:  true,
		HasCredentialKey: true,
		HasFlowAdapter:   true,
	},
	ProviderJunie: {
		ID:               ProviderJunie,
		DisplayName:      "JetBrains Junie (CLI / Token)",
		CLIBinary:        "junie",
		CanRunAPI:        false,
		TakesCredential:  true,
		HasTransportAlt:  false,
		HasCredentialKey: true,
		HasFlowAdapter:   true,
	},
	ProviderOllama: {
		ID:               ProviderOllama,
		DisplayName:      "Ollama (Local / Aider & HTTP)",
		CLIBinary:        "ollama",
		CanRunAPI:        false,
		TakesCredential:  false,
		HasTransportAlt:  true,
		HasCredentialKey: true,
		HasFlowAdapter:   true,
	},
	ProviderDevin: {
		ID:              ProviderDevin,
		DisplayName:     "Devin CLI (Cognition)",
		CLIBinary:       "devin",
		CanRunAPI:       false,
		HasTransportAlt: false,
		HasFlowAdapter:  true,
	},
}

// Provider returns the ProviderDescriptor for the given provider id.
// Returns false if the provider is not registered.
func Provider(id string) (ProviderDescriptor, bool) {
	desc, ok := registry[id]
	return desc, ok
}

// CLIBinaryMap returns the map that the adapters consume: the provider id to
// the system CLI binary whose presence on PATH means the provider can run in
// local CLI mode. It is derived from the registry, so the two cannot drift.
func CLIBinaryMap() map[string]string {
	out := make(map[string]string)
	for id, desc := range registry {
		if desc.CLIBinary != "" {
			out[id] = desc.CLIBinary
		}
	}
	return out
}

// AllProviders returns all registered provider descriptors in canonical order.
func AllProviders() []ProviderDescriptor {
	out := make([]ProviderDescriptor, 0, len(providerOrder))
	for _, id := range providerOrder {
		out = append(out, registry[id])
	}
	return out
}

// AllProviderIDs returns all registered provider ids in canonical order.
// The order is defined by providerOrder and is stable across calls.
func AllProviderIDs() []string {
	out := make([]string, len(providerOrder))
	copy(out, providerOrder)
	return out
}

// HasCLIBinary reports whether the given provider has a CLI binary
// whose presence on PATH means it can run in local CLI mode.
func HasCLIBinary(provider string) (string, bool) {
	desc, ok := registry[provider]
	if !ok {
		return "", false
	}
	return desc.CLIBinary, ok
}

// CanRunAPI reports whether the given provider can run in API mode.
func CanRunAPI(provider string) bool {
	desc, ok := registry[provider]
	if !ok {
		return false
	}
	return desc.CanRunAPI
}

// TakesCredential reports whether the given provider takes a credential.
func TakesCredential(provider string) bool {
	desc, ok := registry[provider]
	if !ok {
		return false
	}
	return desc.TakesCredential
}

// HasTransportAlternative reports whether the given provider offers
// more than one transport (CLI and API).
func HasTransportAlternative(provider string) bool {
	desc, ok := registry[provider]
	if !ok {
		return false
	}
	return desc.HasTransportAlt
}

// IsSupportedProvider reports whether the given provider id is one of the
// registered providers. This is used by Config.AddCustomModel to validate
// the provider field instead of a hard-coded switch.
func IsSupportedProvider(provider string) bool {
	_, ok := registry[provider]
	return ok
}
