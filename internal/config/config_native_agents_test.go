package config_test

import (
	"context"
	"github.com/yan2005dris-afk/pandorx/internal/config"
	"testing"
)

// TestNativeAgentsPersistInTheMachine: S1, the map survives a reload and a
// rejected value leaves the stored map untouched.
func TestNativeAgentsPersistInTheMachine(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	machine, err := config.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatal(err)
	}
	svc := config.NewConfigService(machine, config.NewConfigStoreFS(t.TempDir()))
	if err := svc.SetNativeAgent(ctx, "claude-code", "reviewer", "strict-reviewer"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetNativeAgent(ctx, "claude-code", "reviewer", "../bad"); err == nil {
		t.Fatal("want rejection of an invalid name")
	}
	reloaded, _ := config.NewMachineConfigStoreFS(home)
	got, err := config.NewConfigService(reloaded, nil).NativeAgents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got["claude-code"]["reviewer"] != "strict-reviewer" {
		t.Fatalf("native agents = %v", got)
	}
}
