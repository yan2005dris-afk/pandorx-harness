package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestProviderServiceProjectsTheCatalog checks the read of the machine and of
// the opened workspace: the workspace model appears and the roles resolve.
func TestProviderServiceProjectsTheCatalog(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PANDORX_HOME", filepath.Join(home, ".pandorx"))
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
	if len(catalog.Roles) != 4 {
		t.Fatalf("roles = %d, want 4", len(catalog.Roles))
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
