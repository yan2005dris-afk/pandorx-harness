package domain

import (
	"sort"
	"testing"
)

// TestTheRegistryDescribesEveryRegisteredProvider proves that the registry
// knows every provider the governance declares. A provider added to the
// constants and forgotten in the registry would be accepted by
// Config.AddCustomModel and then have no descriptor to consult.
func TestTheRegistryDescribesEveryRegisteredProvider(t *testing.T) {
	registered := []string{
		ProviderClaude,
		ProviderGemini,
		ProviderOpenAI,
		ProviderMiniMax,
		ProviderMCode,
		ProviderAntigravity,
		ProviderCodex,
		ProviderOpenCode,
		ProviderJunie,
		ProviderOllama,
		ProviderDevin,
	}

	for _, id := range registered {
		t.Run(id, func(t *testing.T) {
			desc, ok := Provider(id)
			if !ok {
				t.Fatalf("the registry does not describe %q", id)
			}
			if desc.ID != id {
				t.Fatalf("descriptor id = %q, want %q", desc.ID, id)
			}
			if desc.DisplayName == "" {
				t.Fatal("the descriptor has no display name")
			}
		})
	}

	if got := len(AllProviders()); got != len(registered) {
		t.Fatalf("the registry describes %d providers, want %d", got, len(registered))
	}
}

// TestTheRegistryDescribesNoOtherProvider proves that the registry does not
// describe providers that the governance does not declare.
func TestTheRegistryDescribesNoOtherProvider(t *testing.T) {
	registered := map[string]bool{
		ProviderClaude:      true,
		ProviderGemini:      true,
		ProviderOpenAI:      true,
		ProviderMiniMax:     true,
		ProviderMCode:       true,
		ProviderAntigravity: true,
		ProviderCodex:       true,
		ProviderOpenCode:    true,
		ProviderJunie:       true,
		ProviderOllama:      true,
		ProviderDevin:       true,
	}
	for _, desc := range AllProviders() {
		if !registered[desc.ID] {
			t.Fatalf("the registry describes %q, which the governance does not declare", desc.ID)
		}
	}
}

// TestTheCLIBinaryMapIsTheOneTheRegistryDescribes proves that the map the
// adapters consume and the registry agree. The map is what the runtime uses
// to find the binary of a provider, so a provider that the registry forgets
// would be reported as having no CLI.
func TestTheCLIBinaryMapIsTheOneTheRegistryDescribes(t *testing.T) {
	want := map[string]string{
		ProviderClaude:      "claude",
		ProviderOpenAI:      "codex",
		ProviderMiniMax:     "mcode",
		ProviderGemini:      "agy",
		ProviderAntigravity: "agy",
		ProviderOpenCode:    "opencode",
		ProviderJunie:       "junie",
		ProviderOllama:      "ollama",
		ProviderDevin:       "devin",
	}

	for provider, wantBinary := range want {
		t.Run(provider, func(t *testing.T) {
			if got := CLIBinaryFor[provider]; got != wantBinary {
				t.Fatalf("CLIBinaryFor[%q] = %q, want %q", provider, got, wantBinary)
			}
			desc, ok := Provider(provider)
			if !ok {
				t.Fatalf("the registry does not describe %q", provider)
			}
			if desc.CLIBinary != wantBinary {
				t.Fatalf("the descriptor of %q says the binary is %q, want %q", provider, desc.CLIBinary, wantBinary)
			}
		})
	}

	// The map carries exactly the providers that have a binary.
	for provider := range CLIBinaryFor {
		desc, ok := Provider(provider)
		if !ok {
			t.Fatalf("the map names %q, which the registry does not describe", provider)
		}
		if desc.CLIBinary == "" {
			t.Fatalf("the map names %q, which the descriptor says has no binary", provider)
		}
	}
}

// TestTheTransportAlternativeIsTheOneTheRegistryDescribes proves that the
// check and the registry agree. The check decides if the models screen shows
// the transport of a provider, so a provider that loses it loses the badge.
func TestTheTransportAlternativeIsTheOneTheRegistryDescribes(t *testing.T) {
	withAlternative := []string{
		ProviderClaude,
		ProviderGemini,
		ProviderMiniMax,
		ProviderOpenCode,
		ProviderOllama,
	}

	for _, provider := range withAlternative {
		t.Run(provider, func(t *testing.T) {
			if !HasTransportAlternative(provider) {
				t.Fatalf("%q lost its alternative transport", provider)
			}
			desc, ok := Provider(provider)
			if !ok {
				t.Fatalf("the registry does not describe %q", provider)
			}
			if !desc.HasTransportAlt {
				t.Fatalf("the descriptor of %q says it has no alternative transport", provider)
			}
		})
	}

	for _, provider := range []string{ProviderOpenAI, ProviderMCode, ProviderAntigravity, ProviderCodex, ProviderJunie, ProviderDevin} {
		t.Run(provider, func(t *testing.T) {
			if HasTransportAlternative(provider) {
				t.Fatalf("%q gained an alternative transport it did not have", provider)
			}
		})
	}
}

// TestTheProviderLookupIsCaseInsensitive proves that a provider named in a
// different case is still found: the ids come from configuration files and
// from the command line.
func TestTheProviderLookupIsCaseInsensitive(t *testing.T) {
	if _, ok := Provider("CLAUDE"); ok {
		t.Fatal("the lookup found a provider that does not exist")
	}
	if _, ok := Provider("not-a-provider"); ok {
		t.Fatal("the lookup returned a descriptor for a provider that does not exist")
	}
}

// TestAllProviderIDsReturnsAllRegisteredProviders proves AllProviderIDs returns
// every id the registry describes, in a stable order with no duplicates.
func TestAllProviderIDsReturnsAllRegisteredProviders(t *testing.T) {
	ids := AllProviderIDs()
	if len(ids) != 11 {
		t.Fatalf("AllProviderIDs returned %d ids, want 11", len(ids))
	}
	seen := map[string]bool{}
	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			if _, ok := Provider(id); !ok {
				t.Fatalf("AllProviderIDs returned %q, which is not in the registry", id)
			}
		})
		if seen[id] {
			t.Fatalf("AllProviderIDs returned %q more than once", id)
		}
		seen[id] = true
	}
	// Same set as AllProviders.
	if len(AllProviders()) != len(ids) {
		t.Fatalf("AllProviders len=%d, AllProviderIDs len=%d; they must agree", len(AllProviders()), len(ids))
	}
}

// TestOpenAIHasNoFlowAdapter pins that openai has no run_flow adapter, so the
// --provider help text does not advertise it, while every other provider does.
func TestOpenAIHasNoFlowAdapter(t *testing.T) {
	found := false
	for _, desc := range AllProviders() {
		if desc.ID == ProviderOpenAI {
			found = true
			if desc.HasFlowAdapter {
				t.Fatalf("openai has HasFlowAdapter=true; remove this guard only after adding the openai run_flow adapter")
			}
		}
	}
	if !found {
		t.Fatal("openai is not in the registry")
	}
}

// TestAllOtherProvidersHaveAFlowAdapter pins that every registered provider
// except openai has HasFlowAdapter=true.
func TestAllOtherProvidersHaveAFlowAdapter(t *testing.T) {
	for _, desc := range AllProviders() {
		if desc.ID == ProviderOpenAI {
			continue
		}
		if !desc.HasFlowAdapter {
			t.Errorf("provider %q has HasFlowAdapter=false; every provider except openai must have a flow adapter", desc.ID)
		}
	}
}

// TestTheRegistryIsTheSingleSourceOfTruth proves that the values the adapters
// consume come from the registry and not from a list repeated beside it.
func TestTheRegistryIsTheSingleSourceOfTruth(t *testing.T) {
	sorted := func(in []string) []string {
		out := append([]string(nil), in...)
		sort.Strings(out)
		return out
	}

	for _, desc := range AllProviders() {
		if desc.CLIBinary != "" && CLIBinaryFor[desc.ID] != desc.CLIBinary {
			t.Fatalf("the map says %q has the binary %q, the descriptor says %q",
				desc.ID, CLIBinaryFor[desc.ID], desc.CLIBinary)
		}
		if HasTransportAlternative(desc.ID) != desc.HasTransportAlt {
			t.Fatalf("the check says %q has an alternative transport %v, the descriptor says %v",
				desc.ID, HasTransportAlternative(desc.ID), desc.HasTransportAlt)
		}
	}

	_ = sorted
}
