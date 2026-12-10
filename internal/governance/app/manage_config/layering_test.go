package manage_config_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// TestTheCredentialBelongsToTheMachine covers S1 and S2: the key is written
// in the configuration of the machine, and the configuration of a project
// never contributes one.
func TestTheCredentialBelongsToTheMachine(t *testing.T) {
	home := t.TempDir()
	workspace := t.TempDir()
	machine, err := manageconfigfs.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatalf("the store of the machine: %v", err)
	}
	project := manageconfigfs.NewConfigStoreFS(workspace)
	svc := manage_config.NewService(machine, project)

	if err := svc.SetAPIKey(context.Background(), governance.ProviderGemini, "the-machine-key"); err != nil {
		t.Fatalf("set the key: %v", err)
	}

	// The key landed in the machine.
	machinePath := filepath.Join(home, ".pandorx", "config.json")
	if _, err := os.Stat(machinePath); err != nil {
		t.Fatalf("the key did not land in the machine: %v", err)
	}
	// And it did not land in the project.
	projectPath := filepath.Join(workspace, ".pandorx", "config.json")
	if data, err := os.ReadFile(projectPath); err == nil {
		t.Fatalf("the project holds a configuration: %s", data)
	}

	key, err := svc.GetAPIKey(context.Background(), governance.ProviderGemini)
	if err != nil {
		t.Fatalf("get the key: %v", err)
	}
	if key != "the-machine-key" {
		t.Errorf("the key resolves to %q, want the one of the machine", key)
	}
}

// TestTheProjectDoesNotContributeACredential covers S2: the layer of a
// credential is not negotiable. A credential written by hand in the
// configuration of a project is not read.
func TestTheProjectDoesNotContributeACredential(t *testing.T) {
	home := t.TempDir()
	workspace := t.TempDir()
	project := manageconfigfs.NewConfigStoreFS(workspace)
	// A hand-written credential in the project.
	if err := os.MkdirAll(filepath.Join(workspace, ".pandorx"), 0o700); err != nil {
		t.Fatalf("the directory: %v", err)
	}
	hand := []byte(`{"schema_version":1,"api_keys":{"gemini":"the-project-key"}}`)
	if err := os.WriteFile(filepath.Join(workspace, ".pandorx", "config.json"), hand, 0o600); err != nil {
		t.Fatalf("the hand-written configuration: %v", err)
	}
	machine, err := manageconfigfs.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatalf("the store of the machine: %v", err)
	}
	svc := manage_config.NewService(machine, project)

	key, err := svc.GetAPIKey(context.Background(), governance.ProviderGemini)
	if err != nil {
		t.Fatalf("get the key: %v", err)
	}
	if key != "" {
		t.Errorf("the key resolves to %q, want none: a credential of a project is not read", key)
	}
}

// TestTheMachineHoldsRoleAssignmentsAuthoritatively covers S1: role assignments
// are persisted to machine configuration to eliminate per-directory drift.
func TestTheMachineHoldsRoleAssignmentsAuthoritatively(t *testing.T) {
	home := t.TempDir()
	workspace := t.TempDir()
	machine, err := manageconfigfs.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatalf("the store of the machine: %v", err)
	}
	project := manageconfigfs.NewConfigStoreFS(workspace)
	svc := manage_config.NewService(machine, project)

	if err := svc.SetRoleAssignments(context.Background(), governance.RoleAssignments{
		ImplementerModel: "the-machine-model",
	}); err != nil {
		t.Fatalf("set the assignments: %v", err)
	}
	// Verify written to machine and NOT to workspace
	if _, err := os.Stat(filepath.Join(home, ".pandorx", "config.json")); err != nil {
		t.Fatalf("machine config was not created: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, ".pandorx", "config.json")); err == nil {
		t.Fatalf("workspace config was unexpectedly created")
	}

	assignments, err := svc.GetRoleAssignments(context.Background())
	if err != nil {
		t.Fatalf("get the assignments: %v", err)
	}
	if assignments.ImplementerModel != "the-machine-model" {
		t.Errorf("the implementer runs %q, want the one of the machine", assignments.ImplementerModel)
	}
}
