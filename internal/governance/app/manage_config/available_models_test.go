package manage_config

import (
	"context"
	"os/exec"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// availableStore is a configuration store that holds one configuration.
type availableStore struct {
	cfg *governance.Config
}

func (s *availableStore) Load() (*governance.Config, error) { return s.cfg, nil }

func (s *availableStore) Save(cfg *governance.Config) error {
	s.cfg = cfg
	return nil
}

// withoutEnvironmentKeys empties the environment credentials, so the test
// decides which providers have a key.
func withoutEnvironmentKeys(t *testing.T) {
	t.Helper()
	for _, name := range []string{"ANTHROPIC_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY", "OPENAI_API_KEY", "OPENCODE_API_KEY", "OPENCODE_ZEN_API_KEY", "JUNIE_API_KEY"} {
		t.Setenv(name, "")
	}
	origLookPath := lookPath
	lookPath = func(string) (string, error) {
		return "", exec.ErrNotFound
	}
	t.Cleanup(func() { lookPath = origLookPath })
}

func isSessionOrFreeProvider(provider string) bool {
	return provider == governance.ProviderAntigravity ||
		provider == governance.ProviderCodex ||
		provider == governance.ProviderOpenCode ||
		provider == governance.ProviderJunie ||
		provider == governance.ProviderDevin
}

func TestGetAvailableModelsOffersOnlyTheProvidersWithACredential(t *testing.T) {
	withoutEnvironmentKeys(t)

	machine := &availableStore{cfg: governance.NewConfig()}
	if err := machine.cfg.SetAPIKey(governance.ProviderClaude, "sk-ant-test"); err != nil {
		t.Fatalf("set key: %v", err)
	}
	service := NewService(machine, &availableStore{cfg: governance.NewConfig()})

	models, err := service.GetAvailableModels(context.Background())
	if err != nil {
		t.Fatalf("available models: %v", err)
	}
	if len(models) == 0 {
		t.Fatal("the models of the provider with a credential are missing")
	}
	for _, model := range models {
		// Antigravity, Codex, and OpenCode carry their own session or free CLI models,
		// so they are offered without a credential. Every other provider needs one.
		if isSessionOrFreeProvider(model.Provider) {
			continue
		}
		if model.Provider != governance.ProviderClaude {
			t.Fatalf("a model nobody can pay for was offered: %s (%s)", model.ID, model.Provider)
		}
	}
}

// TestGetAvailableModelsOffersTheModelsThatCarryTheirOwnSession proves that
// the runtimes that authenticate themselves are offered without a credential:
// the person logged into the agent, and the agent talks to the model with that
// session.
func TestGetAvailableModelsOffersTheModelsThatCarryTheirOwnSession(t *testing.T) {
	withoutEnvironmentKeys(t)

	service := NewService(&availableStore{cfg: governance.NewConfig()}, &availableStore{cfg: governance.NewConfig()})

	models, err := service.GetAvailableModels(context.Background())
	if err != nil {
		t.Fatalf("available models: %v", err)
	}
	if len(models) == 0 {
		t.Fatal("the models of the agents that carry their own session are missing")
	}
	for _, model := range models {
		if !isSessionOrFreeProvider(model.Provider) {
			t.Fatalf("a model that needs a credential was offered: %s (%s)", model.ID, model.Provider)
		}
	}
}

func TestGetAvailableModelsCarriesTheCustomModelsOfTheProviderWithACredential(t *testing.T) {
	withoutEnvironmentKeys(t)

	machine := &availableStore{cfg: governance.NewConfig()}
	if err := machine.cfg.SetAPIKey(governance.ProviderClaude, "sk-ant-test"); err != nil {
		t.Fatalf("set key: %v", err)
	}
	project := &availableStore{cfg: governance.NewConfig()}
	if err := project.cfg.AddCustomModel(governance.ModelCatalogEntry{
		ID:       "claude-mio",
		Provider: governance.ProviderClaude,
	}); err != nil {
		t.Fatalf("add custom model: %v", err)
	}
	service := NewService(machine, project)

	models, err := service.GetAvailableModels(context.Background())
	if err != nil {
		t.Fatalf("available models: %v", err)
	}
	found := false
	for _, model := range models {
		if model.ID == "claude-mio" {
			found = true
		}
	}
	if !found {
		t.Fatal("the custom model of the provider with a credential is missing")
	}
}

// TestGetAvailableModelsHonorsCLIMode proves that a provider configured with
// mode "cli" offers its models even without a saved API key, mirroring
// Antigravity and Codex which carry their own session.
func TestGetAvailableModelsHonorsCLIMode(t *testing.T) {
	withoutEnvironmentKeys(t)

	machine := &availableStore{cfg: governance.NewConfig()}
	if err := machine.cfg.SetProviderMode(governance.ProviderClaude, "cli"); err != nil {
		t.Fatalf("set provider mode: %v", err)
	}
	service := NewService(machine, &availableStore{cfg: governance.NewConfig()})

	models, err := service.GetAvailableModels(context.Background())
	if err != nil {
		t.Fatalf("available models: %v", err)
	}
	if len(models) == 0 {
		t.Fatal("the models of a provider in CLI mode are missing")
	}
	for _, model := range models {
		if model.Provider != governance.ProviderClaude && !isSessionOrFreeProvider(model.Provider) {
			t.Fatalf("a model nobody can pay for was offered: %s (%s)", model.ID, model.Provider)
		}
	}
	foundClaude := false
	for _, model := range models {
		if model.Provider == governance.ProviderClaude {
			foundClaude = true
		}
	}
	if !foundClaude {
		t.Fatal("claude models are missing even though mode is cli")
	}
}

// TestGetAvailableModelsAutoDetectsInstalledCLIBinary proves that when a CLI
// binary (such as "claude") is found on PATH via LookPath, its models are offered
// even without a saved API key and without an explicit "cli" provider_mode setting.
func TestGetAvailableModelsAutoDetectsInstalledCLIBinary(t *testing.T) {
	withoutEnvironmentKeys(t)

	origLookPath := lookPath
	lookPath = func(bin string) (string, error) {
		if bin == "claude" {
			return "/usr/local/bin/claude", nil
		}
		return "", exec.ErrNotFound
	}
	t.Cleanup(func() { lookPath = origLookPath })

	service := NewService(&availableStore{cfg: governance.NewConfig()}, &availableStore{cfg: governance.NewConfig()})
	models, err := service.GetAvailableModels(context.Background())
	if err != nil {
		t.Fatalf("available models: %v", err)
	}

	foundClaude := false
	for _, m := range models {
		if m.Provider == governance.ProviderClaude {
			foundClaude = true
			break
		}
	}
	if !foundClaude {
		t.Fatal("expected claude models to be offered when claude binary is found on PATH")
	}
}
