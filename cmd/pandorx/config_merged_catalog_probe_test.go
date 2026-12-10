package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTheListModelsShowsTheMergedCatalog covers S3: the command shows the
// models of the project, the models of the machine and the official ones. A
// model that the setup registered has to show up here, or registering it
// was pointless.
func TestTheListModelsShowsTheMergedCatalog(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	workspace := t.TempDir()

	// A model of the machine and one of the project.
	machineDir := filepath.Join(home, ".pandorx")
	if err := os.MkdirAll(machineDir, 0o700); err != nil {
		t.Fatalf("the directory of the machine: %v", err)
	}
	machine := `{"schema_version":1,"custom_models":[{"id":"machine-model","provider":"gemini","display_name":"M","input_cost_per_m_token":1,"output_cost_per_m_token":1}]}`
	if err := os.WriteFile(filepath.Join(machineDir, "config.json"), []byte(machine), 0o600); err != nil {
		t.Fatalf("the configuration of the machine: %v", err)
	}
	projectDir := filepath.Join(workspace, ".pandorx")
	if err := os.MkdirAll(projectDir, 0o700); err != nil {
		t.Fatalf("the directory of the project: %v", err)
	}
	project := `{"schema_version":1,"custom_models":[{"id":"project-model","provider":"gemini","display_name":"P","input_cost_per_m_token":1,"output_cost_per_m_token":1}]}`
	if err := os.WriteFile(filepath.Join(projectDir, "config.json"), []byte(project), 0o600); err != nil {
		t.Fatalf("the configuration of the project: %v", err)
	}

	out, err := executeCapability(t, "config", "list-models", "--dir", workspace)
	if err != nil {
		t.Fatalf("list-models: %v", err)
	}
	for _, id := range []string{"machine-model", "project-model"} {
		if !strings.Contains(out, id) {
			t.Errorf("the catalog does not show %q: %s", id, out)
		}
	}
}
