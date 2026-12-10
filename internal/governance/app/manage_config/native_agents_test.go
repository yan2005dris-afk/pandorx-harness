package manage_config_test

import (
	"context"
	"testing"

	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
)

// TestNativeAgentsPersistInTheMachine: S1, the map survives a reload and a
// rejected value leaves the stored map untouched.
func TestNativeAgentsPersistInTheMachine(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	machine, err := manageconfigfs.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatal(err)
	}
	svc := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(t.TempDir()))
	if err := svc.SetNativeAgent(ctx, "claude-code", "reviewer", "strict-reviewer"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetNativeAgent(ctx, "claude-code", "reviewer", "../bad"); err == nil {
		t.Fatal("want rejection of an invalid name")
	}
	reloaded, _ := manageconfigfs.NewMachineConfigStoreFS(home)
	got, err := manage_config.NewService(reloaded, nil).NativeAgents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got["claude-code"]["reviewer"] != "strict-reviewer" {
		t.Fatalf("native agents = %v", got)
	}
}
