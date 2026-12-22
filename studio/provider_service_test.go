package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// providerServiceHome isolates the machine configuration of the test.
func providerServiceHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PANDORX_HOME", filepath.Join(home, ".pandorx"))
	return home
}

// TestProviderServiceProjectsTheCatalog checks the read of the machine and of
// the opened workspace: the workspace model appears and the roles resolve.
func TestProviderServiceProjectsTheCatalog(t *testing.T) {
	providerServiceHome(t)
	workspace := t.TempDir()
	dir := filepath.Join(workspace, ".pandorx")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("create workspace config: %v", err)
	}
	content := `{"schema_version":1,"custom_models":[{"id":"devin/studio-workspace","provider":"devin","display_name":"Devin Studio Workspace"}]}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(content), 0o600); err != nil {
		t.Fatalf("write workspace config: %v", err)
	}

	catalog, err := NewProviderService(&WorkspaceService{workspace: workspace}).Providers()
	if err != nil {
		t.Fatalf("Providers: %v", err)
	}
	// The planner was folded into the orchestrator: only the three agent
	// roles are projected.
	if len(catalog.Roles) != 3 {
		t.Fatalf("roles = %d, want 3", len(catalog.Roles))
	}
	for _, role := range catalog.Roles {
		if role.Model == "" {
			t.Errorf("role %q has no model", role.ID)
		}
	}
	for _, provider := range catalog.Providers {
		for _, model := range provider.Models {
			if model.ID == "devin/studio-workspace" {
				return
			}
		}
	}
	t.Fatal("the model of the opened workspace is not projected")
}

// TestProviderServiceAssignsRoleModel checks the write path of the service:
// the chosen model is persisted for its role and the updated catalog returns.
func TestProviderServiceAssignsRoleModel(t *testing.T) {
	home := providerServiceHome(t)
	service := NewProviderService(&WorkspaceService{workspace: t.TempDir()})

	catalog, err := service.Providers()
	if err != nil {
		t.Fatalf("Providers: %v", err)
	}
	if len(catalog.Providers) == 0 || len(catalog.Providers[0].Models) == 0 {
		t.Fatal("the catalog has no model to assign")
	}
	target := catalog.Providers[0].Models[0].ID

	updated, err := service.AssignRole("reviewer", target)
	if err != nil {
		t.Fatalf("AssignRole: %v", err)
	}
	found := false
	for _, role := range updated.Roles {
		if role.ID == "reviewer" {
			found = true
			if role.Model != target {
				t.Errorf("reviewer model = %q, want %q", role.Model, target)
			}
		}
	}
	if !found {
		t.Fatal("the reviewer role is not projected")
	}

	data, err := os.ReadFile(filepath.Join(home, ".pandorx", "config.json"))
	if err != nil {
		t.Fatalf("read saved config: %v", err)
	}
	var saved struct {
		RoleAssignments struct {
			ReviewerModel string `json:"reviewer_model"`
		} `json:"role_assignments"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatalf("unmarshal saved config: %v", err)
	}
	if saved.RoleAssignments.ReviewerModel != target {
		t.Errorf("persisted reviewer model = %q, want %q", saved.RoleAssignments.ReviewerModel, target)
	}
}
