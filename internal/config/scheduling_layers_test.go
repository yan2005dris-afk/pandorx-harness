package config_test

import (
	"context"
	"github.com/yan2005dris-afk/pandorx/internal/config"
	"path/filepath"
	"testing"
)

func TestGetSchedulingConfigResolvesWorkspaceOverMachine(t *testing.T) {
	home, workspace := t.TempDir(), t.TempDir()
	probeWrite(t, filepath.Join(home, ".pandorx", "config.json"),
		`{"schema_version":1,"scheduling":{"global_limit":2,"provider_limits":{"claude":1}}}`)
	probeWrite(t, filepath.Join(workspace, ".pandorx", "config.json"),
		`{"schema_version":1,"scheduling":{"provider_limits":{"claude":3,"gemini":2},"priority_aging_wait":"20m"}}`)
	machine, err := config.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatalf("machine store: %v", err)
	}
	svc := config.NewConfigService(machine, config.NewConfigStoreFS(workspace))

	cfg, source, err := svc.GetSchedulingConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if source != "workspace" {
		t.Fatalf("source = %q, want workspace", source)
	}
	if cfg.GlobalLimit != 2 || cfg.ProviderLimits["claude"] != 3 || cfg.ProviderLimits["gemini"] != 2 {
		t.Fatalf("limits = %+v, want machine global and merged provider limits", cfg)
	}
	if cfg.PriorityAgingWait != "20m" || cfg.RetryAfterCap != "15m" {
		t.Fatalf("durations = aging %q cap %q, want workspace aging and default cap", cfg.PriorityAgingWait, cfg.RetryAfterCap)
	}
}

func TestGetSchedulingConfigDefaultsAndRejectsInvalidLimits(t *testing.T) {
	home, workspace := t.TempDir(), t.TempDir()
	machine, err := config.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatalf("machine store: %v", err)
	}
	svc := config.NewConfigService(machine, config.NewConfigStoreFS(workspace))
	cfg, source, err := svc.GetSchedulingConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if source != "default" || cfg.GlobalLimit != 0 || cfg.FallbackMode != "off" {
		t.Fatalf("default resolution = %+v source=%q", cfg, source)
	}

	probeWrite(t, filepath.Join(workspace, ".pandorx", "config.json"),
		`{"schema_version":1,"scheduling":{"global_limit":-1}}`)
	if _, _, err := svc.GetSchedulingConfig(context.Background()); err == nil {
		t.Fatal("a negative global limit was accepted")
	}
}
