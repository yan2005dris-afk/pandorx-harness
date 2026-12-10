package manage_config_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// fakeStore is an in-memory ConfigStore used to drive Service tests without the filesystem.
type fakeStore struct {
	cfg     *governance.Config
	loadErr error
	saveErr error
}

func (f *fakeStore) Load() (*governance.Config, error) {
	if f.loadErr != nil {
		return nil, f.loadErr
	}
	if f.cfg == nil {
		return governance.NewConfig(), nil
	}
	// Return a deep copy so in-memory mutations do not leak back into the
	// store until Save commits them. This matches the real FileConfigStore
	// behavior where each Load decodes a fresh struct from JSON.
	clone := *f.cfg
	clone.CustomModels = append([]governance.ModelCatalogEntry(nil), f.cfg.CustomModels...)
	clone.APIKeys = make(map[string]string, len(f.cfg.APIKeys))
	for k, v := range f.cfg.APIKeys {
		clone.APIKeys[k] = v
	}
	return &clone, nil
}

func (f *fakeStore) Save(c *governance.Config) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	// Take a snapshot so callers cannot retroactively mutate persisted state.
	snap := *c
	snap.CustomModels = append([]governance.ModelCatalogEntry(nil), c.CustomModels...)
	snap.APIKeys = make(map[string]string, len(c.APIKeys))
	for k, v := range c.APIKeys {
		snap.APIKeys[k] = v
	}
	f.cfg = &snap
	return nil
}

func newFileBackedService(t *testing.T) (*manage_config.Service, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".pandorx"), 0755); err != nil {
		t.Fatal(err)
	}
	store := manageconfigfs.NewConfigStoreFS(dir)
	return manage_config.NewService(store, store), dir
}

func TestServiceAddCustomModelPersists(t *testing.T) {
	svc, _ := newFileBackedService(t)
	ctx := context.Background()

	entry := governance.ModelCatalogEntry{
		ID: "custom-x", Provider: governance.ProviderOpenAI, DisplayName: "Custom X",
		InputCostPerMToken: 0.5, OutputCostPerMToken: 1.5,
		RecommendedRoles: []string{"reviewer"},
	}
	if err := svc.AddCustomModel(ctx, entry); err != nil {
		t.Fatalf("AddCustomModel: %v", err)
	}

	cat, err := svc.GetCombinedCatalog(ctx)
	if err != nil {
		t.Fatalf("GetCombinedCatalog: %v", err)
	}
	if len(cat) == 0 || cat[0].ID != "custom-x" {
		t.Fatalf("expected custom-x first, got: %#v", cat)
	}
}

func TestServiceAddCustomModelRejectsInvalid(t *testing.T) {
	svc, _ := newFileBackedService(t)
	ctx := context.Background()

	bad := governance.ModelCatalogEntry{
		ID:                  "claude-sonnet-4-6", // collides with official
		Provider:            governance.ProviderClaude,
		InputCostPerMToken:  1,
		OutputCostPerMToken: 1,
	}
	err := svc.AddCustomModel(ctx, bad)
	if err == nil {
		t.Fatalf("expected error for collision, got nil")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected 'already exists', got: %v", err)
	}
}

func TestServiceRoleAssignmentsRoundTrip(t *testing.T) {
	svc, _ := newFileBackedService(t)
	ctx := context.Background()

	want := governance.RoleAssignments{
		OrchestratorModel: "claude-sonnet-4-6",
		ImplementerModel:  "gemini-3-flash",
		ReviewerModel:     "gemini-3.8-flash",
		DirectFulfillment: true,
	}
	if err := svc.SetRoleAssignments(ctx, want); err != nil {
		t.Fatalf("SetRoleAssignments: %v", err)
	}

	got, err := svc.GetRoleAssignments(ctx)
	if err != nil {
		t.Fatalf("GetRoleAssignments: %v", err)
	}
	if got.OrchestratorModel != want.OrchestratorModel {
		t.Fatalf("OrchestratorModel: got %q want %q", got.OrchestratorModel, want.OrchestratorModel)
	}
	if !got.DirectFulfillment {
		t.Fatalf("DirectFulfillment lost")
	}

	if err := svc.SetAllowModelOverride(ctx, true); err != nil {
		t.Fatalf("SetAllowModelOverride: %v", err)
	}
	gotAfterOverride, err := svc.GetRoleAssignments(ctx)
	if err != nil {
		t.Fatalf("GetRoleAssignments after override: %v", err)
	}
	if !gotAfterOverride.AllowModelOverride {
		t.Fatalf("AllowModelOverride lost: expected true")
	}
}

func TestServiceRoleAssignmentsDefaultsWhenUnset(t *testing.T) {
	svc, _ := newFileBackedService(t)
	ctx := context.Background()

	got, err := svc.GetRoleAssignments(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.OrchestratorModel == "" {
		t.Fatalf("OrchestratorModel default empty")
	}
	if got.ImplementerModel == "" {
		t.Fatalf("ImplementerModel default empty")
	}
	if got.ReviewerModel == "" {
		t.Fatalf("ReviewerModel default empty")
	}
	if got.DirectFulfillment {
		t.Fatalf("DirectFulfillment default should be false")
	}
}

func TestServiceAddCustomModelPropagatesStoreErrors(t *testing.T) {
	store := &fakeStore{loadErr: errors.New("disk on fire")}
	svc := manage_config.NewService(store, store)
	err := svc.AddCustomModel(context.Background(), governance.ModelCatalogEntry{
		ID: "x", Provider: governance.ProviderGemini, DisplayName: "x",
		InputCostPerMToken: 1, OutputCostPerMToken: 1,
	})
	if err == nil {
		t.Fatalf("expected error when store Load fails")
	}
	if !strings.Contains(err.Error(), "load config") {
		t.Fatalf("expected wrapped load error, got: %v", err)
	}
}

func TestServiceAddCustomModelDoesNotMutateOnSaveFailure(t *testing.T) {
	store := &fakeStore{}
	svc2 := manage_config.NewService(store, store)
	entry := governance.ModelCatalogEntry{
		ID: "ok", Provider: governance.ProviderGemini, DisplayName: "OK",
		InputCostPerMToken: 1, OutputCostPerMToken: 1,
	}
	// Successful path mutates.
	if err := svc2.AddCustomModel(context.Background(), entry); err != nil {
		t.Fatal(err)
	}

	// Now flip Save to fail and ensure we do not lose the previous persisted state.
	store.saveErr = errors.New("write fail")
	entry2 := entry
	entry2.ID = "second"
	if err := svc2.AddCustomModel(context.Background(), entry2); err == nil {
		t.Fatalf("expected save error")
	}

	// Previous persisted cfg must remain intact.
	if len(store.cfg.CustomModels) != 1 || store.cfg.CustomModels[0].ID != "ok" {
		t.Fatalf("failed Save must not corrupt store state: %+v", store.cfg.CustomModels)
	}
}
