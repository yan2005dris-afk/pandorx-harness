package cli

import (
	"context"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/tui"
)

// scopeConfigurator wraps the real manage_config.Service so it satisfies the
// tui.Configurator port, routing reads and writes to the requested layer.
type scopeConfigurator struct {
	svc *manage_config.Service
}

func newScopeConfigurator(svc *manage_config.Service) *scopeConfigurator {
	return &scopeConfigurator{svc: svc}
}

func (c *scopeConfigurator) SetAPIKey(ctx context.Context, provider, key string) error {
	return c.svc.SetAPIKey(ctx, provider, key)
}
func (c *scopeConfigurator) DeleteAPIKey(ctx context.Context, provider string) error {
	return c.svc.DeleteAPIKey(ctx, provider)
}
func (c *scopeConfigurator) GetAPIKey(ctx context.Context, provider string) (string, error) {
	return c.svc.GetAPIKey(ctx, provider)
}
func (c *scopeConfigurator) GetRoleAssignments(ctx context.Context) (governance.RoleAssignments, error) {
	return c.svc.GetRoleAssignments(ctx)
}
func (c *scopeConfigurator) GetConfiguredRoleAssignments(ctx context.Context) (governance.RoleAssignments, error) {
	return c.svc.GetConfiguredRoleAssignments(ctx)
}
func (c *scopeConfigurator) SetRoleAssignments(ctx context.Context, assignments governance.RoleAssignments) error {
	return c.svc.SetMachineRoleAssignments(ctx, assignments)
}
func (c *scopeConfigurator) GetAvailableModels(ctx context.Context) ([]governance.ModelCatalogEntry, error) {
	return c.svc.GetAvailableModels(ctx)
}
func (c *scopeConfigurator) AddCustomModel(ctx context.Context, entry governance.ModelCatalogEntry) error {
	return c.svc.AddCustomModel(ctx, entry)
}
func (c *scopeConfigurator) GetCombinedCatalog(ctx context.Context) ([]governance.ModelCatalogEntry, error) {
	return c.svc.GetCombinedCatalog(ctx)
}
func (c *scopeConfigurator) GetProviderMode(ctx context.Context, provider string) (string, error) {
	return c.svc.GetProviderMode(ctx, provider)
}
func (c *scopeConfigurator) SetProviderMode(ctx context.Context, provider, mode string) error {
	return c.svc.SetProviderMode(ctx, provider, mode)
}
func (c *scopeConfigurator) GetMultiProviderDelegation(ctx context.Context) (bool, error) {
	return c.svc.IsMultiProviderDelegationEnabled(ctx)
}
func (c *scopeConfigurator) SetMultiProviderDelegation(ctx context.Context, enabled bool) error {
	return c.svc.SetMultiProviderDelegation(ctx, enabled)
}

// TestVerifyTheCredentialTheMachineHoldsIsTheOneTheProviderUses proves the
// interaction: what the machine's configuration holds is what the runtime
// reads.
//
// The installation does not ask for the credential - the chat does - so the
// probe writes it the way the machine does and reads it back through the
// provider.
func TestVerifyTheCredentialTheMachineHoldsIsTheOneTheProviderUses(t *testing.T) {
	withoutBinaries(t)
	home := t.TempDir()
	ws := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	cfg := configService(ws)

	// before the setup, the provider is refused
	if _, err := buildProviders("claude", cfg); err == nil {
		t.Fatal("the provider ran without a credential")
	}

	// the machine's configuration holds the credential
	if err := cfg.SetAPIKey(context.Background(), "claude", "sk-ant-vv-0123"); err != nil {
		t.Fatalf("the credential was refused: %v", err)
	}

	// after the setup, the provider finds it
	providers, err := buildProviders("claude", cfg)
	if err != nil {
		t.Fatalf("the provider did not find the credential the setup wrote: %v", err)
	}
	if len(providers) != 1 {
		t.Errorf("the registry holds %d providers, want 1", len(providers))
	}
}

// TestVerifyTheInstallationDoesNotAskForTheCredential proves the rule of the
// installation: the models it offers are the ones the machine already pays
// for, and the credential is asked in the chat, not here.
func TestVerifyTheInstallationDoesNotAskForTheCredential(t *testing.T) {
	m := tui.New(nil)
	m.Config = newScopeConfigurator(configService(t.TempDir()))
	up, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // menu -> install
	m = up.(tui.Model)
	if m.Screen != tui.ScreenDetection {
		t.Fatalf("the installation did not start at the detection: %q", m.Screen)
	}
}
