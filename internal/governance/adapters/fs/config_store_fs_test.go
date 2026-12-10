package fs_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func TestFileConfigStoreSaveAndLoad(t *testing.T) {
	dir := t.TempDir()
	store := fs.NewConfigStoreFS(dir)

	cfg := governance.NewConfig()
	if err := cfg.SetAPIKey("gemini", "AIza-test"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.AddCustomModel(governance.ModelCatalogEntry{
		ID: "custom-test", Provider: governance.ProviderGemini, DisplayName: "Custom",
		InputCostPerMToken: 0.1, OutputCostPerMToken: 0.2,
		RecommendedRoles: []string{"reviewer"},
	}); err != nil {
		t.Fatal(err)
	}
	cfg.SetRoleAssignments(governance.RoleAssignments{
		OrchestratorModel: "claude-3-7-sonnet-20250219",
		ImplementerModel:  "gemini-2.5-flash",
		ReviewerModel:     "gemini-2.5-pro",
		DirectFulfillment: true,
	})

	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.SchemaVersion != governance.CurrentConfigSchemaVersion {
		t.Fatalf("SchemaVersion=%d, want %d", loaded.SchemaVersion, governance.CurrentConfigSchemaVersion)
	}
	if loaded.APIKeys["gemini"] != "AIza-test" {
		t.Fatalf("API key lost: %q", loaded.APIKeys["gemini"])
	}
	if len(loaded.CustomModels) != 1 || loaded.CustomModels[0].ID != "custom-test" {
		t.Fatalf("custom model lost: %+v", loaded.CustomModels)
	}
	if !loaded.RoleAssignments.DirectFulfillment {
		t.Fatalf("DirectFulfillment lost")
	}
}

func TestFileConfigStoreLoadMissingFileReturnsEmpty(t *testing.T) {
	dir := t.TempDir()
	store := fs.NewConfigStoreFS(dir)

	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SchemaVersion != governance.CurrentConfigSchemaVersion {
		t.Fatalf("fresh config SchemaVersion=%d, want %d", cfg.SchemaVersion, governance.CurrentConfigSchemaVersion)
	}
	if len(cfg.APIKeys) != 0 {
		t.Fatalf("fresh config should have no API keys, got %d", len(cfg.APIKeys))
	}
}

func TestFileConfigStoreLoadReadOnlyMissingFileDoesNotCreateIt(t *testing.T) {
	dir := t.TempDir()
	store := fs.NewConfigStoreFS(dir)

	cfg, err := store.LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SchemaVersion != governance.CurrentConfigSchemaVersion {
		t.Fatalf("fresh config SchemaVersion=%d, want %d", cfg.SchemaVersion, governance.CurrentConfigSchemaVersion)
	}
	if _, err := os.Stat(store.Path()); !os.IsNotExist(err) {
		t.Fatalf("read-only load created config path: stat err=%v", err)
	}
}

func TestFileConfigStoreLoadReadOnlyMigratesInMemory(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".pandorx"), 0755); err != nil {
		t.Fatal(err)
	}
	legacy := []byte("{\"api_keys\":{\"claude\":\"sk-ant-legacy\"}}\n")
	path := filepath.Join(dir, ".pandorx", "config.json")
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}

	cfg, err := fs.NewConfigStoreFS(dir).LoadReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SchemaVersion != governance.CurrentConfigSchemaVersion || cfg.APIKeys["claude"] != "sk-ant-legacy" {
		t.Fatalf("read-only migration returned unexpected config: %+v", cfg)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(legacy) {
		t.Fatalf("read-only load changed config bytes: got %q, want %q", got, legacy)
	}
}

// TestFileConfigStoreLegacyJSONMigrates ensures a config.json file from before
// the schema_version field existed is loaded, migrated, and persisted with
// schema_version=1 without losing the user's data.
func TestFileConfigStoreLegacyJSONMigrates(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".pandorx"), 0755); err != nil {
		t.Fatal(err)
	}
	legacy := []byte(`{"api_keys":{"claude":"sk-ant-legacy","openai":"sk-proj-legacy"}}` + "\n")
	if err := os.WriteFile(filepath.Join(dir, ".pandorx", "config.json"), legacy, 0600); err != nil {
		t.Fatal(err)
	}

	store := fs.NewConfigStoreFS(dir)
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SchemaVersion != governance.CurrentConfigSchemaVersion {
		t.Fatalf("after load SchemaVersion=%d, want %d", cfg.SchemaVersion, governance.CurrentConfigSchemaVersion)
	}
	if cfg.APIKeys["claude"] != "sk-ant-legacy" {
		t.Fatalf("legacy Claude key lost")
	}
	if cfg.APIKeys["openai"] != "sk-proj-legacy" {
		t.Fatalf("legacy OpenAI key lost")
	}

	// Re-read raw to confirm the file now contains the new schema version.
	data, err := os.ReadFile(filepath.Join(dir, ".pandorx", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var peek map[string]interface{}
	if err := json.Unmarshal(data, &peek); err != nil {
		t.Fatal(err)
	}
	sv, ok := peek["schema_version"]
	if !ok {
		t.Fatalf("on-disk file still lacks schema_version field: %s", string(data))
	}
	// json numbers decode to float64
	if sv.(float64) != float64(governance.CurrentConfigSchemaVersion) {
		t.Fatalf("on-disk schema_version=%v, want %d", sv, governance.CurrentConfigSchemaVersion)
	}
}

func TestFileConfigStoreRefusesInvalidJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".pandorx"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".pandorx", "config.json"), []byte("not-json"), 0600); err != nil {
		t.Fatal(err)
	}

	store := fs.NewConfigStoreFS(dir)
	if _, err := store.Load(); err == nil {
		t.Fatalf("expected error on invalid JSON")
	}
}

func TestWorkspaceNavigationSettingsRoundTrip(t *testing.T) {
	root := t.TempDir()
	store := fs.NewConfigStoreFS(root)
	config := governance.NewConfig()
	config.ProjectName = "keep-this"
	if err := store.Save(config); err != nil {
		t.Fatal(err)
	}
	service := manage_config.NewService(nil, store)
	before, err := service.NavigationSettings()
	if err != nil || before["java"] {
		t.Fatalf("legacy configuration enabled Java: %v, %v", before, err)
	}
	if err := service.SetNavigationLanguage("java", true); err != nil {
		t.Fatal(err)
	}
	onDisk, err := fs.NewConfigStoreFS(root).Load()
	if err != nil || !onDisk.NavigationLanguages["java"] || onDisk.NavigationLanguages["go"] || onDisk.ProjectName != "keep-this" {
		t.Fatalf("unexpected persisted configuration: %+v, %v", onDisk, err)
	}
	if err := service.SetNavigationLanguage("java", false); err != nil {
		t.Fatal(err)
	}
	after, err := service.NavigationSettings()
	if err != nil || after["java"] {
		t.Fatalf("Java remained enabled: %v, %v", after, err)
	}
}
