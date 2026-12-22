// Package registry builds one run-flow provider by id, shared by every
// inbound adapter: the CLI composes its --provider spec here, and the broker
// that serves Studio can build the provider of a chat turn without importing
// the CLI layer.
package registry

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/config"
	"github.com/yan2005dris-afk/pandorx/internal/provider"
	"github.com/yan2005dris-afk/pandorx/internal/provider/antigravity"
	"github.com/yan2005dris-afk/pandorx/internal/provider/claude"
	"github.com/yan2005dris-afk/pandorx/internal/provider/codex"
	"github.com/yan2005dris-afk/pandorx/internal/provider/devin"
	"github.com/yan2005dris-afk/pandorx/internal/provider/gemini"
	"github.com/yan2005dris-afk/pandorx/internal/provider/junie"
	"github.com/yan2005dris-afk/pandorx/internal/provider/mcode"
	"github.com/yan2005dris-afk/pandorx/internal/provider/minimax"
	"github.com/yan2005dris-afk/pandorx/internal/provider/ollama"
	"github.com/yan2005dris-afk/pandorx/internal/provider/opencode"
)

// providerKey resolves the credential of a provider.
//
// A provider that needs a credential and has none is refused: the message
// says how to store one, because a credential that nobody can find is a
// credential that is not there.
func providerKey(cfg *config.ConfigService, provider string) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("the provider %q needs a credential and there is no configuration to read one from", provider)
	}
	key, err := cfg.GetAPIKey(context.Background(), provider)
	if err != nil {
		return "", fmt.Errorf("read the credential of %q: %w", provider, err)
	}
	if strings.TrimSpace(key) == "" {
		return "", fmt.Errorf("the provider %q needs a credential: store one with `pandorx config set-key %s <key>`", provider, provider)
	}
	return key, nil
}

// providerBuilder constructs a single provider given the resolved transport
// context. mode is the effective mode (after config.EffectiveMode).
type providerBuilder func(cfg *config.ConfigService, hasCLI bool, mode string) (provider.Provider, error)

// providerBuilders maps each provider id to its factory function. Adding a
// provider to this table is all that is required to make it buildable by
// buildProviderInstance; there is no switch to extend.
var providerBuilders = map[string]providerBuilder{
	config.ProviderClaude:  buildClaudeProvider,
	config.ProviderGemini:  buildGeminiProvider,
	config.ProviderMiniMax: buildMiniMaxProvider,
	config.ProviderOpenAI:  buildOpenAIProvider,
	config.ProviderJunie: func(cfg *config.ConfigService, _ bool, _ string) (provider.Provider, error) {
		return Junie(cfg), nil
	},
	config.ProviderOllama: buildOllamaProvider,
	config.ProviderCodex: func(_ *config.ConfigService, _ bool, _ string) (provider.Provider, error) {
		return codex.New(), nil
	},
	config.ProviderAntigravity: func(_ *config.ConfigService, _ bool, _ string) (provider.Provider, error) {
		return antigravity.New(), nil
	},
	config.ProviderMCode: func(_ *config.ConfigService, _ bool, _ string) (provider.Provider, error) {
		return mcode.New(), nil
	},
	config.ProviderDevin: func(_ *config.ConfigService, _ bool, _ string) (provider.Provider, error) {
		return devin.New(), nil
	},
	config.ProviderOpenCode: func(cfg *config.ConfigService, _ bool, _ string) (provider.Provider, error) {
		return OpenCode(cfg), nil
	},
}

func buildClaudeProvider(cfg *config.ConfigService, hasCLI bool, mode string) (provider.Provider, error) {
	if mode == "cli" && hasCLI {
		return claude.New(), nil
	}
	key, err := providerKey(cfg, config.ProviderClaude)
	if err != nil {
		return nil, err
	}
	return claude.NewWithAPIKey(key), nil
}

func buildGeminiProvider(cfg *config.ConfigService, hasCLI bool, mode string) (provider.Provider, error) {
	if mode == "cli" && hasCLI {
		return antigravity.New(), nil
	}
	key, err := providerKey(cfg, config.ProviderGemini)
	if err != nil {
		return nil, err
	}
	return gemini.New(gemini.NewHTTPAPIStrategy(key)), nil
}

func buildMiniMaxProvider(cfg *config.ConfigService, hasCLI bool, mode string) (provider.Provider, error) {
	if mode == "cli" && hasCLI {
		return mcode.New(), nil
	}
	key, err := providerKey(cfg, config.ProviderMiniMax)
	if err != nil {
		return nil, err
	}
	return minimax.NewProvider(key), nil
}

// buildOpenAIProvider is in the table so openai is a valid prefix; the adapter
// is not yet implemented.
func buildOpenAIProvider(cfg *config.ConfigService, _ bool, _ string) (provider.Provider, error) {
	if _, err := providerKey(cfg, config.ProviderOpenAI); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("provider %q is selectable in the model catalog but has no run_flow adapter", config.ProviderOpenAI)
}

// buildOllamaProvider passes the raw saved mode (not the effective mode) to
// NewWithConfig, matching the behaviour of the original switch case.
func buildOllamaProvider(cfg *config.ConfigService, _ bool, _ string) (provider.Provider, error) {
	var rawMode string
	if cfg != nil {
		rawMode, _ = cfg.GetProviderMode(context.Background(), config.ProviderOllama)
	}
	return ollama.NewWithConfig(rawMode), nil
}

// buildProviderInstance builds a single provider according to the configured
// transport mode (CLI local vs API key). Construction is resolved through
// providerBuilders — there is no hand-written switch on provider IDs.
func buildProviderInstance(providerID string, cfg *config.ConfigService) (provider.Provider, error) {
	desc, ok := config.Provider(providerID)
	if !ok {
		return nil, fmt.Errorf("provider %q is not registered", providerID)
	}

	factory, ok := providerBuilders[providerID]
	if !ok {
		return nil, fmt.Errorf("provider %q cannot be built by buildProviderInstance", providerID)
	}

	_, err := exec.LookPath(desc.CLIBinary)
	hasCLI := desc.CLIBinary != "" && err == nil

	var saved string
	if cfg != nil {
		saved, _ = cfg.GetProviderMode(context.Background(), providerID)
	}
	mode := config.EffectiveMode(saved, hasCLI, availableModesForCLI(hasCLI))

	return factory(cfg, hasCLI, mode)
}

// availableModesForCLI returns the supported transport modes depending on
// whether the CLI binary is present.
func availableModesForCLI(hasCLI bool) []string {
	if hasCLI {
		return []string{"cli", "api"}
	}
	return []string{"api"}
}

// BuildOne builds the provider registered under id with the transport,
// credential and adapter the configuration of the machine selects.
func BuildOne(id string, cfg *config.ConfigService) (provider.Provider, error) {
	return buildProviderInstance(id, cfg)
}

// OpenCode builds the OpenCode adapter with the credential and mode stored in
// the configuration of the machine.
func OpenCode(cfg *config.ConfigService) *opencode.Provider {
	var key, mode string
	if cfg != nil {
		key, _ = cfg.GetAPIKey(context.Background(), config.ProviderOpenCode)
		mode, _ = cfg.GetProviderMode(context.Background(), config.ProviderOpenCode)
	}
	return opencode.NewWithConfig(key, mode)
}

// Junie builds the Junie adapter with the credential stored in the
// configuration of the machine.
func Junie(cfg *config.ConfigService) *junie.Provider {
	var key string
	if cfg != nil {
		key, _ = cfg.GetAPIKey(context.Background(), config.ProviderJunie)
	}
	return junie.NewWithConfig(key)
}
