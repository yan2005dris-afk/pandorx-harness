package cli

import (
	"context"
	"strings"
	"testing"

	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// credentialConfig builds a configuration whose machine holds the given key.
func credentialConfig(t *testing.T, provider, key string) *manage_config.Service {
	withoutBinaries(t)
	t.Helper()
	// The environment must not answer for the machine: a test that means to
	// prove the configuration is read proves nothing if the env can answer
	// too.
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")

	machine, err := manageconfigfs.NewMachineConfigStoreFS(t.TempDir())
	if err != nil {
		t.Fatalf("the store of the machine: %v", err)
	}
	svc := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(t.TempDir()))
	if key != "" {
		if err := svc.SetAPIKey(context.Background(), provider, key); err != nil {
			t.Fatalf("store the credential: %v", err)
		}
	}
	return svc
}

// TestTheProviderRegistryReadsTheCredential covers S4: the credential that
// the configuration holds is the one the provider runs with.
func TestTheProviderRegistryReadsTheCredential(t *testing.T) {
	cfg := credentialConfig(t, governance.ProviderGemini, "the-machine-key")

	providers, err := buildProviders("gemini", cfg)
	if err != nil {
		t.Fatalf("build the registry: %v", err)
	}
	if len(providers) != 1 {
		t.Fatalf("the registry holds %d providers, want one", len(providers))
	}
	if providers[0].Name() != "gemini" {
		t.Errorf("the provider is %q, want gemini", providers[0].Name())
	}
}

// TestTheProviderRegistryRefusesAProviderWithoutACredential covers S4: a
// provider that needs a credential and has none is refused before anything
// runs, and the refusal says how to store one.
func TestTheProviderRegistryRefusesAProviderWithoutACredential(t *testing.T) {
	cfg := credentialConfig(t, governance.ProviderGemini, "")

	_, err := buildProviders("gemini", cfg)
	if err == nil {
		t.Fatal("expected the registry to refuse a provider without a credential")
	}
	if !strings.Contains(err.Error(), "config set-key gemini") {
		t.Errorf("the refusal does not say how to store one: %v", err)
	}
}

// TestTheProviderRegistryNeedsNoCredentialForTheMock covers S4: the mock
// runs without a credential, so the default path of the command is not
// blocked by a machine that has no key yet.
func TestTheProviderRegistryNeedsNoCredentialForTheMock(t *testing.T) {
	cfg := credentialConfig(t, governance.ProviderGemini, "")

	providers, err := buildProviders("mock", cfg)
	if err != nil {
		t.Fatalf("build the registry: %v", err)
	}
	if len(providers) != 1 || providers[0].Name() != "mock" {
		t.Fatalf("the registry holds %+v, want the mock", providers)
	}
}

// TestTheProviderRegistryDoesNotRunAProviderWithoutAConfiguration covers the
// absence of a machine: there is no configuration to read a credential from,
// and the refusal says so.
func TestTheProviderRegistryDoesNotRunAProviderWithoutAConfiguration(t *testing.T) {
	withoutBinaries(t)
	_, err := buildProviders("gemini", nil)
	if err == nil {
		t.Fatal("expected the registry to refuse a provider without a configuration")
	}
	if !strings.Contains(err.Error(), "configuration") {
		t.Errorf("the refusal does not say what is missing: %v", err)
	}
}

func TestTheProviderRegistryRefusesUnsupportedOpenAIInsteadOfSilentlyMocking(t *testing.T) {
	providers, err := buildProviders("openai:planner", nil)
	if err == nil || providers != nil || !strings.Contains(err.Error(), "no run_flow adapter") {
		t.Fatalf("providers = %#v, err = %v; want explicit unsupported-provider error", providers, err)
	}
}

// TestTheProviderRegistryRefusesARuntimeWithoutAnAdapterInsteadOfSilentlyMocking
// proves that a runtime the catalog offers but that pandorx cannot execute is
// refused with a message.
func TestTheProviderRegistryRefusesARuntimeWithoutAnAdapterInsteadOfSilentlyMocking(t *testing.T) {
	for _, runtime := range []string{"openai:implementer", "openai"} {
		providers, err := buildProviders(runtime, nil)
		if err == nil || providers != nil {
			t.Fatalf("the runtime %q was accepted: %+v", runtime, providers)
		}
		if !strings.Contains(err.Error(), "no run_flow adapter") {
			t.Fatalf("the refusal of %q does not say why: %v", runtime, err)
		}
	}
}

// TestTheProviderRegistryBuildsCodexProvider proves that codex can now be built
// as a run_flow provider.
func TestTheProviderRegistryBuildsCodexProvider(t *testing.T) {
	providers, err := buildProviders("codex", nil)
	if err != nil {
		t.Fatalf("buildProviders(codex): unexpected error: %v", err)
	}
	if len(providers) != 1 || providers[0].Name() != "codex" {
		t.Fatalf("unexpected providers: %+v", providers)
	}

	aliasProviders, err := buildProviders("codex:planner,worker", nil)
	if err != nil {
		t.Fatalf("buildProviders(codex:aliases): unexpected error: %v", err)
	}
	if len(aliasProviders) != 2 {
		t.Fatalf("expected 2 alias providers, got %d", len(aliasProviders))
	}
	if aliasProviders[0].Name() != "planner" || aliasProviders[1].Name() != "worker" {
		t.Errorf("unexpected aliases: %q, %q", aliasProviders[0].Name(), aliasProviders[1].Name())
	}
}
