package manage_config_test

import (
	"context"
	"maps"
	"testing"

	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func TestNativeRoleModelsPersistAndLayer(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	workspace := t.TempDir()
	machine, err := manageconfigfs.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatal(err)
	}
	project := manageconfigfs.NewConfigStoreFS(workspace)
	svc := manage_config.NewService(machine, project)

	// Unconfigured returns defaults.
	gotDefaults, err := svc.NativeRoleModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(gotDefaults, governance.DefaultNativeRoleModels()) {
		t.Fatalf("defaults = %v, want %v", gotDefaults, governance.DefaultNativeRoleModels())
	}

	// Project override applies when machine has not overridden that role.
	projCfg := governance.NewConfig()
	if err := projCfg.SetNativeRoleModels(map[string]string{"researcher": governance.NativeTierFast}); err != nil {
		t.Fatal(err)
	}
	if err := project.Save(projCfg); err != nil {
		t.Fatal(err)
	}
	gotProject, err := svc.NativeRoleModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if gotProject["researcher"] != governance.NativeTierFast {
		t.Fatalf("project override researcher = %q, want fast", gotProject["researcher"])
	}

	// Machine configuration persists across reloads and takes precedence.
	wantMachine := map[string]string{
		"researcher":   governance.NativeTierReasoning,
		"implementer":  governance.NativeTierReasoning,
		"reviewer":     governance.NativeTierReasoning,
		"orchestrator": governance.NativeTierFast,
	}
	if err := svc.SetNativeRoleModels(ctx, wantMachine); err != nil {
		t.Fatal(err)
	}
	// Invalid update leaves stored state intact.
	if err := svc.SetNativeRoleModels(ctx, map[string]string{"": "fast"}); err == nil {
		t.Fatal("expected validation error for empty role")
	}

	reloadedMachine, err := manageconfigfs.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatal(err)
	}
	reloadedSvc := manage_config.NewService(reloadedMachine, manageconfigfs.NewConfigStoreFS(workspace))
	gotReloaded, err := reloadedSvc.NativeRoleModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(gotReloaded, wantMachine) {
		t.Fatalf("reloaded = %v, want %v", gotReloaded, wantMachine)
	}
}

func TestNativeProviderRoleModelsPersistAndLayer(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	workspace := t.TempDir()
	machine, err := manageconfigfs.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatal(err)
	}
	project := manageconfigfs.NewConfigStoreFS(workspace)
	svc := manage_config.NewService(machine, project)

	// Project override applies when machine has not overridden that (provider, role).
	projCfg := governance.NewConfig()
	if err := projCfg.SetNativeProviderRoleModel("claude", "researcher", "haiku"); err != nil {
		t.Fatal(err)
	}
	if err := project.Save(projCfg); err != nil {
		t.Fatal(err)
	}

	if err := svc.SetNativeProviderRoleModel(ctx, "claude", "implementer", "claude-sonnet-4-6"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetNativeProviderRoleModel(ctx, "antigravity", "reviewer", "gemini-4-argon-high"); err != nil {
		t.Fatal(err)
	}
	// Invalid role fails without mutating saved state.
	if err := svc.SetNativeProviderRoleModel(ctx, "claude", "orchestrator", "opus"); err == nil {
		t.Fatal("expected error for non-subagent role")
	}

	reloadedMachine, err := manageconfigfs.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatal(err)
	}
	reloadedSvc := manage_config.NewService(reloadedMachine, manageconfigfs.NewConfigStoreFS(workspace))
	got, err := reloadedSvc.NativeProviderRoleModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got["claude"]["researcher"] != "haiku" {
		t.Fatalf("claude/researcher = %q, want haiku from project layer", got["claude"]["researcher"])
	}
	if got["claude"]["implementer"] != "claude-sonnet-4-6" {
		t.Fatalf("claude/implementer = %q, want claude-sonnet-4-6", got["claude"]["implementer"])
	}
	if got["antigravity"]["reviewer"] != "gemini-4-argon-high" {
		t.Fatalf("antigravity/reviewer = %q, want gemini-4-argon-high", got["antigravity"]["reviewer"])
	}

	// Clearing machine entry removes it cleanly.
	if err := reloadedSvc.SetNativeProviderRoleModel(ctx, "claude", "implementer", ""); err != nil {
		t.Fatal(err)
	}
	afterClear, err := reloadedSvc.NativeProviderRoleModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if afterClear["claude"]["implementer"] != "" {
		t.Fatalf("expected cleared claude/implementer, got %q", afterClear["claude"]["implementer"])
	}
}
