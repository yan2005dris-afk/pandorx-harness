package domain

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestConfigNewDefaults(t *testing.T) {
	cfg := NewConfig()

	if cfg.SchemaVersion != 1 {
		t.Fatalf("SchemaVersion=%d, want 1", cfg.SchemaVersion)
	}
	if cfg.APIKeys == nil {
		t.Fatalf("APIKeys should be initialized non-nil")
	}
	if len(cfg.CustomModels) != 0 {
		t.Fatalf("CustomModels should be empty by default, got %d", len(cfg.CustomModels))
	}
}

func TestConfigPlannerModelDefaultAndLegacyJSON(t *testing.T) {
	var cfg Config
	if err := json.Unmarshal([]byte(`{"schema_version":1,"api_keys":{},"role_assignments":{"orchestrator_model":"claude-3-7-sonnet-20250219","implementer_model":"gemini-2.5-flash","reviewer_model":"gemini-2.5-pro"}}`), &cfg); err != nil {
		t.Fatalf("unmarshal legacy config: %v", err)
	}

	got := cfg.EffectiveRoleAssignments()
	if got.PlannerModel != DefaultPlannerModel {
		t.Errorf("legacy config planner model = %q, want default %q", got.PlannerModel, DefaultPlannerModel)
	}
	// The models the person had are theirs: a legacy configuration keeps
	// them, migrated to the model that replaces the retired one.
	if got.OrchestratorModel != "claude-sonnet-4-6" {
		t.Errorf("the legacy orchestrator model = %q, want the migrated %q", got.OrchestratorModel, "claude-sonnet-4-6")
	}
	if got.ImplementerModel != "gemini-3.8-flash-medium" || got.ReviewerModel != "gemini-4-argon-medium" {
		t.Errorf("adding the planner changed legacy assignments: %+v", got)
	}
}

func TestConfigAddCustomModelValidation(t *testing.T) {
	cases := []struct {
		name    string
		entry   ModelCatalogEntry
		wantErr string
	}{
		{
			name: "valid entry",
			entry: ModelCatalogEntry{
				ID: "my-custom-1", Provider: ProviderOpenAI,
				DisplayName:         "My Custom 1",
				InputCostPerMToken:  1.0,
				OutputCostPerMToken: 2.0,
				RecommendedRoles:    []string{"reviewer"},
			},
		},
		{
			name: "empty id",
			entry: ModelCatalogEntry{ID: "", Provider: ProviderOpenAI, DisplayName: "x",
				InputCostPerMToken: 1, OutputCostPerMToken: 1},
			wantErr: "id cannot be empty",
		},
		{
			name: "empty provider",
			entry: ModelCatalogEntry{ID: "x", Provider: "", DisplayName: "x",
				InputCostPerMToken: 1, OutputCostPerMToken: 1},
			wantErr: "provider cannot be empty",
		},
		{
			name: "unknown provider",
			entry: ModelCatalogEntry{ID: "x", Provider: "deepseek", DisplayName: "x",
				InputCostPerMToken: 1, OutputCostPerMToken: 1},
			wantErr: "unsupported provider",
		},
		{
			name: "negative input cost",
			entry: ModelCatalogEntry{ID: "x", Provider: ProviderOpenAI,
				InputCostPerMToken: -1, OutputCostPerMToken: 1},
			wantErr: "input cost cannot be negative",
		},
		{
			name: "negative output cost",
			entry: ModelCatalogEntry{ID: "x", Provider: ProviderOpenAI,
				InputCostPerMToken: 1, OutputCostPerMToken: -1},
			wantErr: "output cost cannot be negative",
		},
		{
			name: "collides with official id",
			entry: ModelCatalogEntry{
				ID: "claude-sonnet-4-6", Provider: ProviderClaude,
				DisplayName: "Collision", InputCostPerMToken: 0, OutputCostPerMToken: 0,
			},
			wantErr: "already exists",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := NewConfig()
			err := cfg.AddCustomModel(tc.entry)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("expected no error, got: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got: %v", tc.wantErr, err)
			}
		})
	}
}

func TestConfigAddCustomModelDuplicateRejected(t *testing.T) {
	cfg := NewConfig()
	first := ModelCatalogEntry{
		ID: "custom-1", Provider: ProviderGemini, DisplayName: "First",
		InputCostPerMToken: 0.1, OutputCostPerMToken: 0.4,
	}
	if err := cfg.AddCustomModel(first); err != nil {
		t.Fatal(err)
	}

	dup := first
	dup.DisplayName = "Second"
	err := cfg.AddCustomModel(dup)
	if err == nil {
		t.Fatalf("expected duplicate rejection, got nil")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected 'already exists' error, got: %v", err)
	}

	if got := len(cfg.CustomModels); got != 1 {
		t.Fatalf("CustomModels length=%d after duplicate attempt, want 1", got)
	}
}

func TestConfigGetCombinedCatalog(t *testing.T) {
	cfg := NewConfig()
	_ = cfg.AddCustomModel(ModelCatalogEntry{
		ID: "custom-only", Provider: ProviderGemini, DisplayName: "Custom",
		InputCostPerMToken: 0.1, OutputCostPerMToken: 0.2,
	})

	cat := cfg.GetCombinedCatalog()
	if len(cat) != len(DefaultModelCatalog())+1 {
		t.Fatalf("catalog length=%d, want %d", len(cat), len(DefaultModelCatalog())+1)
	}
	if cat[0].ID != "custom-only" {
		t.Fatalf("expected custom-first, got first=%q", cat[0].ID)
	}
}

func TestConfigEffectiveRoleAssignmentsDefaults(t *testing.T) {
	cfg := NewConfig()
	eff := cfg.EffectiveRoleAssignments()
	if eff.OrchestratorModel == "" {
		t.Fatalf("OrchestratorModel default empty")
	}
	if eff.ImplementerModel == "" {
		t.Fatalf("ImplementerModel default empty")
	}
	if eff.ReviewerModel == "" {
		t.Fatalf("ReviewerModel default empty")
	}
	if eff.DirectFulfillment {
		t.Fatalf("DirectFulfillment default should be false")
	}
}

func TestConfigRoleAssignmentsRoundtrip(t *testing.T) {
	cfg := NewConfig()
	cfg.SetRoleAssignments(RoleAssignments{
		OrchestratorModel:  "claude-3-7-sonnet-20250219",
		ImplementerModel:   "gemini-2.5-flash",
		ReviewerModel:      "gemini-2.5-pro",
		DirectFulfillment:  true,
		AllowModelOverride: true,
	})

	if got := cfg.RoleAssignments.DirectFulfillment; !got {
		t.Fatalf("SetRoleAssignments did not persist DirectFulfillment")
	}
	if got := cfg.RoleAssignments.AllowModelOverride; !got {
		t.Fatalf("SetRoleAssignments did not persist AllowModelOverride")
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	var decoded Config
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.RoleAssignments.OrchestratorModel != "claude-3-7-sonnet-20250219" {
		t.Fatalf("roundtrip lost OrchestratorModel: %q", decoded.RoleAssignments.OrchestratorModel)
	}
	if !decoded.RoleAssignments.DirectFulfillment {
		t.Fatalf("roundtrip lost DirectFulfillment")
	}
	if !decoded.RoleAssignments.AllowModelOverride {
		t.Fatalf("roundtrip lost AllowModelOverride")
	}
}

func TestConfigMigrateLegacyJSON(t *testing.T) {
	// Simula el JSON antiguo sin schema_version ni campos nuevos.
	legacy := []byte(`{"api_keys":{"gemini":"AIzaSy"}}`)

	var decoded Config
	if err := json.Unmarshal(legacy, &decoded); err != nil {
		t.Fatal(err)
	}

	if decoded.SchemaVersion != 0 {
		t.Fatalf("legacy JSON unmarshaled to SchemaVersion=%d, want 0 (zero value)", decoded.SchemaVersion)
	}
	if err := decoded.MigrateLegacy(); err != nil {
		t.Fatal(err)
	}
	if decoded.SchemaVersion != 1 {
		t.Fatalf("MigrateLegacy set SchemaVersion=%d, want 1", decoded.SchemaVersion)
	}
	if decoded.APIKeys["gemini"] != "AIzaSy" {
		t.Fatalf("MigrateLegacy lost API keys")
	}
}

func TestConfigEffectiveRoleAssignmentsPartialOverride(t *testing.T) {
	cfg := NewConfig()
	cfg.SetRoleAssignments(RoleAssignments{
		OrchestratorModel: "claude-sonnet-4-6",
	})

	eff := cfg.EffectiveRoleAssignments()
	if eff.OrchestratorModel != "claude-sonnet-4-6" {
		t.Fatalf("explicit OrchestratorModel lost: %q", eff.OrchestratorModel)
	}
	if eff.ImplementerModel == "" {
		t.Fatalf("ImplementerModel default should fill when empty")
	}
}

// TestConfigProjectNameRoundTrip preserves project_name through JSON marshal/unmarshal.
func TestConfigProjectNameRoundTrip(t *testing.T) {
	cfg := NewConfig()
	cfg.ProjectName = "my-system"

	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"project_name":"my-system"`) {
		t.Fatalf("marshal did not preserve project_name: %s", data)
	}

	var decoded Config
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.ProjectName != "my-system" {
		t.Fatalf("roundtrip lost project_name: %q", decoded.ProjectName)
	}
}

// TestConfigProviderModesDefault checks a fresh config has an empty, non-nil
// provider modes map and GetProviderMode returns "" for every provider.
func TestConfigProviderModesDefault(t *testing.T) {
	cfg := NewConfig()
	if cfg.ProviderModes == nil {
		t.Fatal("ProviderModes should be initialized non-nil")
	}
	if len(cfg.ProviderModes) != 0 {
		t.Fatalf("ProviderModes should be empty, got %d", len(cfg.ProviderModes))
	}
	if got := cfg.GetProviderMode("claude"); got != "" {
		t.Fatalf("GetProviderMode(claude) = %q, want empty", got)
	}
}

// TestConfigProviderModesSetAndGet validates setting and reading modes.
func TestConfigProviderModesSetAndGet(t *testing.T) {
	cfg := NewConfig()

	if err := cfg.SetProviderMode("claude", "cli"); err != nil {
		t.Fatalf("SetProviderMode(claude, cli): %v", err)
	}
	if err := cfg.SetProviderMode("gemini", "api"); err != nil {
		t.Fatalf("SetProviderMode(gemini, api): %v", err)
	}
	if got := cfg.GetProviderMode("claude"); got != "cli" {
		t.Fatalf("GetProviderMode(claude) = %q, want cli", got)
	}
	if got := cfg.GetProviderMode("gemini"); got != "api" {
		t.Fatalf("GetProviderMode(gemini) = %q, want api", got)
	}
}

// TestConfigProviderModesRejectsInvalidMode rejects anything other than
// cli, api, or empty (clear).
func TestConfigProviderModesRejectsInvalidMode(t *testing.T) {
	cfg := NewConfig()
	for _, mode := range []string{"CLI", "API", "local", "remote", "ssh"} {
		if err := cfg.SetProviderMode("claude", mode); err == nil {
			t.Fatalf("SetProviderMode(claude, %q) should have failed", mode)
		}
	}
}

// TestConfigProviderModesClear removes a previously saved mode.
func TestConfigProviderModesClear(t *testing.T) {
	cfg := NewConfig()
	if err := cfg.SetProviderMode("claude", "api"); err != nil {
		t.Fatalf("SetProviderMode(claude, api): %v", err)
	}
	if err := cfg.SetProviderMode("claude", ""); err != nil {
		t.Fatalf("SetProviderMode(claude, ''): %v", err)
	}
	if got := cfg.GetProviderMode("claude"); got != "" {
		t.Fatalf("GetProviderMode(claude) = %q, want empty after clear", got)
	}
}

// TestConfigProviderModesRoundTrip preserves provider_modes through JSON.
func TestConfigProviderModesRoundTrip(t *testing.T) {
	cfg := NewConfig()
	if err := cfg.SetProviderMode("claude", "cli"); err != nil {
		t.Fatalf("SetProviderMode: %v", err)
	}
	if err := cfg.SetProviderMode("minimax", "api"); err != nil {
		t.Fatalf("SetProviderMode: %v", err)
	}

	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"provider_modes`) {
		t.Fatalf("marshal did not preserve provider_modes: %s", data)
	}

	var decoded Config
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.GetProviderMode("claude") != "cli" {
		t.Fatalf("roundtrip lost claude mode: %q", decoded.GetProviderMode("claude"))
	}
	if decoded.GetProviderMode("minimax") != "api" {
		t.Fatalf("roundtrip lost minimax mode: %q", decoded.GetProviderMode("minimax"))
	}
}

// TestConfigMigrateLegacyInitializesProviderModes ensures a legacy payload
// without provider_modes gets a non-nil map after migration.
func TestConfigMigrateLegacyInitializesProviderModes(t *testing.T) {
	legacy := []byte(`{"api_keys":{"gemini":"AIzaSy"}}`)
	var decoded Config
	if err := json.Unmarshal(legacy, &decoded); err != nil {
		t.Fatal(err)
	}
	if err := decoded.MigrateLegacy(); err != nil {
		t.Fatal(err)
	}
	if decoded.ProviderModes == nil {
		t.Fatal("MigrateLegacy should initialize ProviderModes")
	}
}

func TestMultiProviderDelegationConfigAndValidation(t *testing.T) {
	cfg := NewConfig()
	if !cfg.IsMultiProviderDelegationEnabled() {
		t.Fatalf("expected multi-provider delegation to be enabled by default")
	}

	cfg.SetMultiProviderDelegation(false)
	if cfg.IsMultiProviderDelegationEnabled() {
		t.Fatalf("expected multi-provider delegation to be disabled after setting false")
	}

	// In single-provider mode, cross-provider role assignments should fail validation
	crossAssignments := RoleAssignments{
		OrchestratorModel: "claude-opus-4-8",         // provider: claude
		ImplementerModel:  "gemini-3.8-flash-medium", // provider: antigravity / gemini
	}
	if err := cfg.ValidateRoleAssignments(crossAssignments); err == nil {
		t.Fatalf("expected error for cross-provider assignment in single-provider mode, got nil")
	}

	// Same provider assignments should pass validation
	sameAssignments := RoleAssignments{
		OrchestratorModel: "claude-opus-4-8",
		ImplementerModel:  "claude-sonnet-4-6",
		ReviewerModel:     "claude-haiku-4-5",
	}
	if err := cfg.ValidateRoleAssignments(sameAssignments); err != nil {
		t.Fatalf("expected same-provider assignment to pass validation, got: %v", err)
	}
}
