package cli

import (
	"context"
	"testing"

	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/antigravity"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/claude"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/gemini"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/mcode"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/minimax"
)

func newTestConfigWithMode(t *testing.T, provider, key, mode string) *manage_config.Service {
	t.Helper()
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")

	machine, err := manageconfigfs.NewMachineConfigStoreFS(t.TempDir())
	if err != nil {
		t.Fatalf("machine store: %v", err)
	}
	svc := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(t.TempDir()))
	if key != "" {
		if err := svc.SetAPIKey(context.Background(), provider, key); err != nil {
			t.Fatalf("set api key: %v", err)
		}
	}
	if mode != "" {
		if err := svc.SetProviderMode(context.Background(), provider, mode); err != nil {
			t.Fatalf("set provider mode: %v", err)
		}
	}
	return svc
}

// TestBuildProvidersRespectsTransportMode verifies that buildProviders respects
// the configured transport mode (CLI vs API) for minimax, claude, and gemini,
// including their aliases.
func TestBuildProvidersRespectsTransportMode(t *testing.T) {
	t.Run("minimax in cli mode uses local mcode without requiring api key", func(t *testing.T) {
		withFakeBinaries(t, "mcode")
		cfg := newTestConfigWithMode(t, governance.ProviderMiniMax, "", "cli")

		providers, err := buildProviders("minimax", cfg)
		if err != nil {
			t.Fatalf("expected buildProviders to succeed in cli mode without key, got err: %v", err)
		}
		if len(providers) != 1 {
			t.Fatalf("got %d providers, want 1", len(providers))
		}
		np, ok := providers[0].(*namedProvider)
		if !ok {
			t.Fatalf("expected namedProvider, got %T", providers[0])
		}
		if np.Name() != "minimax" {
			t.Errorf("expected provider name minimax, got %s", np.Name())
		}
		if _, ok := np.inner.(*mcode.Provider); !ok {
			t.Errorf("expected inner provider to be *mcode.Provider, got %T", np.inner)
		}
	})

	t.Run("minimax aliases in cli mode use local mcode without requiring api key", func(t *testing.T) {
		withFakeBinaries(t, "mcode")
		cfg := newTestConfigWithMode(t, governance.ProviderMiniMax, "", "cli")

		providers, err := buildProviders("minimax:orchestrator,minimax:implementer", cfg)
		if err != nil {
			t.Fatalf("expected buildProviders to succeed in cli mode without key, got err: %v", err)
		}
		if len(providers) != 2 {
			t.Fatalf("got %d providers, want 2", len(providers))
		}
		for i, wantName := range []string{"orchestrator", "implementer"} {
			np, ok := providers[i].(*namedProvider)
			if !ok {
				t.Fatalf("expected namedProvider, got %T", providers[i])
			}
			if np.Name() != wantName {
				t.Errorf("expected alias %q, got %q", wantName, np.Name())
			}
			if _, ok := np.inner.(*mcode.Provider); !ok {
				t.Errorf("expected inner provider to be *mcode.Provider, got %T", np.inner)
			}
		}
	})

	t.Run("minimax in api mode uses HTTP adapter with key", func(t *testing.T) {
		withoutBinaries(t)
		cfg := newTestConfigWithMode(t, governance.ProviderMiniMax, "mm-key", "api")

		providers, err := buildProviders("minimax", cfg)
		if err != nil {
			t.Fatalf("expected buildProviders to succeed in api mode, got: %v", err)
		}
		if len(providers) != 1 {
			t.Fatalf("got %d providers, want 1", len(providers))
		}
		if _, ok := providers[0].(*minimax.Provider); !ok {
			t.Errorf("expected *minimax.Provider, got %T", providers[0])
		}
	})

	t.Run("minimax in api mode without key fails", func(t *testing.T) {
		withoutBinaries(t)
		cfg := newTestConfigWithMode(t, governance.ProviderMiniMax, "", "api")

		_, err := buildProviders("minimax", cfg)
		if err == nil {
			t.Fatal("expected error in api mode without key, got nil")
		}
	})

	t.Run("claude in cli mode uses claude CLI without api key in env", func(t *testing.T) {
		withFakeBinaries(t, "claude")
		cfg := newTestConfigWithMode(t, governance.ProviderClaude, "", "cli")

		providers, err := buildProviders("claude", cfg)
		if err != nil {
			t.Fatalf("expected buildProviders to succeed in cli mode without key, got err: %v", err)
		}
		if len(providers) != 1 {
			t.Fatalf("got %d providers, want 1", len(providers))
		}
		cp, ok := providers[0].(*claude.Provider)
		if !ok {
			t.Fatalf("expected *claude.Provider, got %T", providers[0])
		}
		if len(cp.ExtraEnv) > 0 {
			t.Errorf("expected no ExtraEnv in cli mode, got %v", cp.ExtraEnv)
		}
	})

	t.Run("claude aliases in cli mode use claude CLI without api key in env", func(t *testing.T) {
		withFakeBinaries(t, "claude")
		cfg := newTestConfigWithMode(t, governance.ProviderClaude, "", "cli")

		providers, err := buildProviders("claude:reviewer,planner", cfg)
		if err != nil {
			t.Fatalf("expected buildProviders to succeed in cli mode without key, got err: %v", err)
		}
		if len(providers) != 2 {
			t.Fatalf("got %d providers, want 2", len(providers))
		}
		for i, wantName := range []string{"reviewer", "planner"} {
			np, ok := providers[i].(*namedProvider)
			if !ok {
				t.Fatalf("expected namedProvider, got %T", providers[i])
			}
			if np.Name() != wantName {
				t.Errorf("expected alias %q, got %q", wantName, np.Name())
			}
			cp, ok := np.inner.(*claude.Provider)
			if !ok {
				t.Fatalf("expected inner *claude.Provider, got %T", np.inner)
			}
			if len(cp.ExtraEnv) > 0 {
				t.Errorf("expected no ExtraEnv in cli mode, got %v", cp.ExtraEnv)
			}
		}
	})

	t.Run("claude in api mode uses claude with api key", func(t *testing.T) {
		withoutBinaries(t)
		cfg := newTestConfigWithMode(t, governance.ProviderClaude, "sk-ant-test", "api")

		providers, err := buildProviders("claude", cfg)
		if err != nil {
			t.Fatalf("expected buildProviders to succeed in api mode, got: %v", err)
		}
		if len(providers) != 1 {
			t.Fatalf("got %d providers, want 1", len(providers))
		}
		cp, ok := providers[0].(*claude.Provider)
		if !ok {
			t.Fatalf("expected *claude.Provider, got %T", providers[0])
		}
		if len(cp.ExtraEnv) == 0 {
			t.Error("expected ExtraEnv with api key in api mode, got none")
		}
	})

	t.Run("gemini in cli mode uses antigravity CLI without requiring api key", func(t *testing.T) {
		withFakeBinaries(t, "agy")
		cfg := newTestConfigWithMode(t, governance.ProviderGemini, "", "cli")

		providers, err := buildProviders("gemini", cfg)
		if err != nil {
			t.Fatalf("expected buildProviders to succeed in cli mode without key, got err: %v", err)
		}
		if len(providers) != 1 {
			t.Fatalf("got %d providers, want 1", len(providers))
		}
		np, ok := providers[0].(*namedProvider)
		if !ok {
			t.Fatalf("expected *namedProvider, got %T", providers[0])
		}
		if np.Name() != "gemini" {
			t.Errorf("expected name gemini, got %s", np.Name())
		}
		if _, ok := np.inner.(*antigravity.Provider); !ok {
			t.Errorf("expected inner provider *antigravity.Provider, got %T", np.inner)
		}
	})

	t.Run("gemini in api mode uses gemini HTTP strategy with key", func(t *testing.T) {
		withoutBinaries(t)
		cfg := newTestConfigWithMode(t, governance.ProviderGemini, "gemini-key", "api")

		providers, err := buildProviders("gemini", cfg)
		if err != nil {
			t.Fatalf("expected buildProviders to succeed in api mode, got: %v", err)
		}
		if len(providers) != 1 {
			t.Fatalf("got %d providers, want 1", len(providers))
		}
		if _, ok := providers[0].(*gemini.Provider); !ok {
			t.Errorf("expected *gemini.Provider, got %T", providers[0])
		}
	})
}
