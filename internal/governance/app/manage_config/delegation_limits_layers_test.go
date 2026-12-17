package manage_config_test

import (
	"context"
	"path/filepath"
	"testing"

	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
)

func TestGetDelegationLimitsConfigResolvesWorkspaceOverMachine(t *testing.T) {
	home, workspace := t.TempDir(), t.TempDir()
	probeWrite(t, filepath.Join(home, ".pandorx", "config.json"),
		`{"schema_version":1,"delegation":{"max_depth":2,"max_children_per_job":4}}`)
	probeWrite(t, filepath.Join(workspace, ".pandorx", "config.json"),
		`{"schema_version":1,"delegation":{"max_children_per_job":6,"max_descendants_total":20}}`)
	machine, err := manageconfigfs.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatalf("machine store: %v", err)
	}
	svc := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(workspace))

	cfg, source, err := svc.GetDelegationLimitsConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if source != "workspace" {
		t.Fatalf("source = %q, want workspace", source)
	}
	if cfg.MaxDepth != 2 || cfg.MaxChildrenPerJob != 6 || cfg.MaxDescendantsTotal != 20 {
		t.Fatalf("limits = %+v, want machine depth and workspace children/descendants", cfg)
	}
}

func TestGetDelegationLimitsConfigDefaultsAndRejectsNegativeLimits(t *testing.T) {
	home, workspace := t.TempDir(), t.TempDir()
	machine, err := manageconfigfs.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatalf("machine store: %v", err)
	}
	svc := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(workspace))

	cfg, source, err := svc.GetDelegationLimitsConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if source != "default" || cfg.MaxDepth != 1 || cfg.MaxChildrenPerJob != 8 || cfg.MaxDescendantsTotal != 16 {
		t.Fatalf("default resolution = %+v source=%q, want 1/8/16 from defaults", cfg, source)
	}

	// An explicit zero is "not configured", not "unlimited": the defaults fill it.
	probeWrite(t, filepath.Join(workspace, ".pandorx", "config.json"),
		`{"schema_version":1,"delegation":{"max_depth":0}}`)
	cfg, source, err = svc.GetDelegationLimitsConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if source != "default" || cfg.MaxDepth != 1 {
		t.Fatalf("zero layer = %+v source=%q, want the default depth", cfg, source)
	}

	probeWrite(t, filepath.Join(workspace, ".pandorx", "config.json"),
		`{"schema_version":1,"delegation":{"max_depth":-1}}`)
	if _, _, err := svc.GetDelegationLimitsConfig(context.Background()); err == nil {
		t.Fatal("a negative max_depth was accepted")
	}
}
