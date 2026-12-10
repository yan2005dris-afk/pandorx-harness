package cli

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unsafe"

	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/claude"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/gemini"
)

func probeWriteFile(ws, body string) error {
	dir := filepath.Join(ws, ".pandorx")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "config.json"), []byte(body), 0o600)
}

func probeSvcAPI(t *testing.T, provider, key string) *manage_config.Service {
	withoutBinaries(t)
	return probeSvc(t, provider, key)
}
func probeSvc(t *testing.T, provider, key string) *manage_config.Service {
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
			t.Fatalf("set: %v", err)
		}
	}
	return svc
}

// PROBE Q1 (S4/INV6): the claude provider carries the machine credential.
func TestProbeQ1_ClaudeProviderCarriesTheMachineCredential(t *testing.T) {
	cfg := probeSvcAPI(t, governance.ProviderClaude, "machine-claude-key")
	providers, err := buildProviders("claude", cfg)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	p, ok := providers[0].(*claude.Provider)
	if !ok {
		t.Fatalf("the provider is %T, want *claude.Provider", providers[0])
	}
	want := "ANTHROPIC_API_KEY=machine-claude-key"
	if len(p.ExtraEnv) != 1 || p.ExtraEnv[0] != want {
		t.Errorf("ExtraEnv is %v, want [%q]", p.ExtraEnv, want)
	}
}

// PROBE Q2 (S4/INV6): the gemini provider carries the machine credential.
func TestProbeQ2_GeminiProviderCarriesTheMachineCredential(t *testing.T) {
	cfg := probeSvcAPI(t, governance.ProviderGemini, "machine-gemini-key")
	providers, err := buildProviders("gemini", cfg)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	gp, ok := providers[0].(*gemini.Provider)
	if !ok {
		t.Fatalf("the provider is %T, want *gemini.Provider", providers[0])
	}
	f := reflect.ValueOf(gp).Elem().FieldByName("strategy")
	f = reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
	strat, ok := f.Interface().(*gemini.HTTPAPIStrategy)
	if !ok {
		t.Fatalf("the strategy is %T, want *gemini.HTTPAPIStrategy", f.Interface())
	}
	if strat.APIKey != "machine-gemini-key" {
		t.Errorf("the strategy carries %q, want machine-gemini-key", strat.APIKey)
	}
}

// PROBE Q3 (S4/INV6): a provider without a credential is refused, and the
// refusal names the command that stores one.
func TestProbeQ3_ProviderWithoutCredentialIsRefused(t *testing.T) {
	cfg := probeSvcAPI(t, governance.ProviderGemini, "")
	_, err := buildProviders("gemini", cfg)
	if err == nil {
		t.Fatal("expected a refusal")
	}
	if !strings.Contains(err.Error(), "pandorx config set-key gemini") {
		t.Errorf("the refusal does not name the command: %v", err)
	}
}

// PROBE Q4 (S4/INV7): the mock needs no credential.
func TestProbeQ4_MockNeedsNoCredential(t *testing.T) {
	cfg := probeSvc(t, governance.ProviderGemini, "")
	providers, err := buildProviders("mock", cfg)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(providers) != 1 || providers[0].Name() != "mock" {
		t.Fatalf("the registry holds %+v, want the mock", providers)
	}
}

// PROBE Q5 (S4/INV4): the environment fallback reaches the provider.
func TestProbeQ5_EnvironmentFallbackReachesTheProvider(t *testing.T) {
	withoutBinaries(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "env-claude-key")
	machine, _ := manageconfigfs.NewMachineConfigStoreFS(t.TempDir())
	cfg := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(t.TempDir()))
	providers, err := buildProviders("claude", cfg)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	p := providers[0].(*claude.Provider)
	want := "ANTHROPIC_API_KEY=env-claude-key"
	if len(p.ExtraEnv) != 1 || p.ExtraEnv[0] != want {
		t.Errorf("ExtraEnv is %v, want [%q]", p.ExtraEnv, want)
	}
}

// PROBE Q6 (S4/INV6): the aliases carry the credential too.
func TestProbeQ6_AliasesCarryTheCredential(t *testing.T) {
	cfg := probeSvcAPI(t, governance.ProviderGemini, "machine-gemini-key")
	providers, err := buildProviders("gemini:one", cfg)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(providers) != 1 {
		t.Fatalf("the registry holds %d providers, want 1", len(providers))
	}
	for _, pr := range providers {
		np, ok := pr.(*namedProvider)
		if !ok {
			t.Fatalf("the provider is %T, want *namedProvider", pr)
		}
		gp, ok := np.inner.(*gemini.Provider)
		if !ok {
			t.Fatalf("the inner provider is %T, want *gemini.Provider", np.inner)
		}
		f := reflect.ValueOf(gp).Elem().FieldByName("strategy")
		f = reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
		strat := f.Interface().(*gemini.HTTPAPIStrategy)
		if strat.APIKey != "machine-gemini-key" {
			t.Errorf("the strategy carries %q, want machine-gemini-key", strat.APIKey)
		}
	}
}

// PROBE Q7 (S4/INV3): a project credential alone does not satisfy a provider.
func TestProbeQ7_ProjectCredentialDoesNotSatisfyAProvider(t *testing.T) {
	withoutBinaries(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	ws := t.TempDir()
	if err := probeWriteFile(ws, `{"schema_version":1,"api_keys":{"gemini":"project-key"}}`); err != nil {
		t.Fatalf("write: %v", err)
	}
	machine, _ := manageconfigfs.NewMachineConfigStoreFS(t.TempDir())
	cfg := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(ws))
	_, err := buildProviders("gemini", cfg)
	if err == nil {
		t.Fatal("expected a refusal: the project credential is not a credential")
	}
	if !strings.Contains(err.Error(), "pandorx config set-key gemini") {
		t.Errorf("the refusal does not name the command: %v", err)
	}
}
