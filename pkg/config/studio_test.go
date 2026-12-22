package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/config"
)

// machineConfig isolates the machine home of the test and writes its config.
func machineConfig(t *testing.T, content string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PANDORX_HOME", filepath.Join(home, ".pandorx"))
	dir := filepath.Join(home, ".pandorx")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("create machine home: %v", err)
	}
	if content == "" {
		return
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func roleByID(t *testing.T, catalog Catalog, id string) Role {
	t.Helper()
	for _, role := range catalog.Roles {
		if role.ID == id {
			return role
		}
	}
	t.Fatalf("role %q not projected", id)
	return Role{}
}

// TestReadNeverProjectsCredentials checks that saved API keys stay out of the
// projection and that the default roles still resolve to runnable models.
func TestReadNeverProjectsCredentials(t *testing.T) {
	const secret = "sk-ant-ficticia-no-debe-salir"
	machineConfig(t, `{"schema_version":1,"api_keys":{"claude":"`+secret+`","openai":"sk-openai-ficticia"}}`)

	catalog, err := Read("")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	data, err := json.Marshal(catalog)
	if err != nil {
		t.Fatalf("marshal catalog: %v", err)
	}
	for _, key := range []string{secret, "sk-openai-ficticia"} {
		if strings.Contains(string(data), key) {
			t.Fatalf("the projection leaked the API key %q", key)
		}
	}
	want := map[string]string{
		"orchestrator": config.DefaultOrchestratorModel,
		"implementer":  config.DefaultImplementerModel,
		"reviewer":     config.DefaultReviewerModel,
	}
	for id, model := range want {
		role := roleByID(t, catalog, id)
		if role.Model != model || role.Provider == "" || !role.Available {
			t.Errorf("role %q = %+v, want model %q with a runnable provider", id, role, model)
		}
	}
	// The planner is no longer an agent: its legacy assignment is not projected.
	if len(catalog.Roles) != len(want) {
		t.Errorf("roles = %+v, want only the %d catalog roles", catalog.Roles, len(want))
	}
	if got := roleByID(t, catalog, "orchestrator").Provider; got != config.ProviderClaude {
		t.Errorf("orchestrator provider = %q, want %q", got, config.ProviderClaude)
	}
}

// TestReadGroupsModelsByProvider checks that a custom model lands in its
// runtime group with the registry label.
func TestReadGroupsModelsByProvider(t *testing.T) {
	machineConfig(t, `{"schema_version":1,"custom_models":[{`+
		`"id":"ollama/studio-test","provider":"ollama","display_name":"Ollama Studio Test",`+
		`"input_cost_per_m_token":0.1,"output_cost_per_m_token":0.2,`+
		`"recommended_roles":["reviewer"]}]}`)

	catalog, err := Read("")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	for _, provider := range catalog.Providers {
		if provider.ID != config.ProviderOllama {
			continue
		}
		desc, _ := config.Provider(config.ProviderOllama)
		if provider.Label != desc.DisplayName || !provider.HasAdapter {
			t.Errorf("ollama group = %q adapter %v, want %q adapter true", provider.Label, provider.HasAdapter, desc.DisplayName)
		}
		if len(provider.Models) != 1 {
			t.Fatalf("ollama models = %d, want 1", len(provider.Models))
		}
		model := provider.Models[0]
		if model.ID != "ollama/studio-test" || model.InputPerMTok != 0.1 || model.OutputPerMTok != 0.2 {
			t.Errorf("model = %+v, want ollama/studio-test at 0.1/0.2", model)
		}
		if len(model.RecommendedRoles) != 1 || model.RecommendedRoles[0] != "reviewer" {
			t.Errorf("recommended roles = %v, want [reviewer]", model.RecommendedRoles)
		}
		return
	}
	t.Error("the ollama provider group is missing")
}

// TestAssignRoleModelPersistsOnlyTheChosenRole checks that the assignment is
// written to the machine configuration, that the API key survives on disk but
// never in the projection, and that the defaults nobody chose are not saved.
func TestAssignRoleModelPersistsOnlyTheChosenRole(t *testing.T) {
	const secret = "sk-ant-ficticia-no-debe-salir"
	machineConfig(t, `{"schema_version":1,"api_keys":{"claude":"`+secret+`"}}`)
	workspace := t.TempDir()

	catalog, err := AssignRoleModel(workspace, "reviewer", config.DefaultReviewerModel)
	if err != nil {
		t.Fatalf("AssignRoleModel: %v", err)
	}
	if role := roleByID(t, catalog, "reviewer"); role.Model != config.DefaultReviewerModel {
		t.Errorf("reviewer model = %q, want %q", role.Model, config.DefaultReviewerModel)
	}

	data, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".pandorx", "config.json"))
	if err != nil {
		t.Fatalf("read saved config: %v", err)
	}
	var saved struct {
		APIKeys         map[string]string `json:"api_keys"`
		RoleAssignments map[string]any    `json:"role_assignments"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatalf("unmarshal saved config: %v", err)
	}
	if saved.APIKeys["claude"] != secret {
		t.Errorf("the API key was lost: %q", saved.APIKeys["claude"])
	}
	if got := saved.RoleAssignments["reviewer_model"]; got != config.DefaultReviewerModel {
		t.Errorf("persisted reviewer model = %v, want %q", got, config.DefaultReviewerModel)
	}
	// A role nobody configured is not persisted with its default.
	if got := saved.RoleAssignments["orchestrator_model"]; got != "" {
		t.Errorf("persisted orchestrator model = %v, want empty", got)
	}

	projected, err := json.Marshal(catalog)
	if err != nil {
		t.Fatalf("marshal catalog: %v", err)
	}
	if strings.Contains(string(projected), secret) {
		t.Errorf("the projection leaked the API key %q", secret)
	}
}

// TestAssignRoleModelRejectsUnknownRoleAndModel checks the two validations
// before anything is written.
func TestAssignRoleModelRejectsUnknownRoleAndModel(t *testing.T) {
	machineConfig(t, "")
	workspace := t.TempDir()

	if _, err := AssignRoleModel(workspace, "planner", config.DefaultReviewerModel); err == nil || !strings.Contains(err.Error(), "unknown role") {
		t.Errorf("unknown role error = %v, want an unknown role rejection", err)
	}
	if _, err := AssignRoleModel(workspace, "reviewer", "no/existe"); err == nil || !strings.Contains(err.Error(), "not in the catalog") {
		t.Errorf("unknown model error = %v, want a catalog rejection", err)
	}
}

// TestGroupByProviderNeverReturnsNullLists checks that clients can iterate
// every list: a model without recommended roles projects as [], never null.
func TestGroupByProviderNeverReturnsNullLists(t *testing.T) {
	providers := groupByProvider([]config.ModelCatalogEntry{{ID: "m", Provider: "opencode", DisplayName: "M"}})
	if len(providers) != 1 || len(providers[0].Models) != 1 {
		t.Fatalf("providers = %+v, want one provider with one model", providers)
	}
	if providers[0].Models[0].RecommendedRoles == nil {
		t.Error("recommendedRoles is nil, want an empty list")
	}
	data, err := json.Marshal(providers[0].Models[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"recommendedRoles":[]`) {
		t.Errorf("model = %s, want an empty recommendedRoles list", data)
	}
}
