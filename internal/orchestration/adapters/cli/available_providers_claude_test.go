package cli

import (
	"context"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/claude"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/testfake"
)

// withFakeClaudeBinary puts an executable named claude on the PATH, and only
// it: the machine running the test may or may not have the real one.
func withFakeClaudeBinary(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	testfake.Install(t, dir, "claude", testfake.Spec{})
	t.Setenv("PATH", dir)
}

func findProvider(providers []run_flow.Provider, name string) run_flow.Provider {
	for _, p := range providers {
		if p.Name() == name {
			return p
		}
	}
	return nil
}

func TestBuildAvailableProvidersRunsClaudeThroughTheLocalBinaryInCLIMode(t *testing.T) {
	tests := []struct {
		name       string
		key        string
		mode       string
		withBinary bool
		wantClaude bool
		wantKeyEnv bool
	}{
		{name: "cli mode with the binary and no key", mode: "cli", withBinary: true, wantClaude: true, wantKeyEnv: false},
		{name: "cli mode with the binary and a key does not expose key in env", key: "k-123", mode: "cli", withBinary: true, wantClaude: true, wantKeyEnv: false},
		{name: "a key without the binary still runs", key: "k-123", mode: "api", wantClaude: true, wantKeyEnv: true},
		{name: "cli mode without the binary is not offered", mode: "cli", wantClaude: false},
		{name: "no mode and no key with binary offers claude via cli", withBinary: true, wantClaude: true, wantKeyEnv: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := probeSvc(t, governance.ProviderClaude, tc.key)
			if tc.mode != "" {
				if err := cfg.SetProviderMode(context.Background(), governance.ProviderClaude, tc.mode); err != nil {
					t.Fatalf("set the mode: %v", err)
				}
			}
			if tc.withBinary {
				withFakeClaudeBinary(t)
			} else {
				t.Setenv("PATH", t.TempDir())
			}

			got := findProvider(BuildAvailableProviders(cfg), "claude")
			if (got != nil) != tc.wantClaude {
				t.Fatalf("claude offered = %v, want %v", got != nil, tc.wantClaude)
			}
			if got == nil {
				return
			}
			p, ok := got.(*claude.Provider)
			if !ok {
				t.Fatalf("the provider is %T, want *claude.Provider", got)
			}
			if hasKey := len(p.ExtraEnv) > 0; hasKey != tc.wantKeyEnv {
				t.Errorf("carries the key = %v, want %v (%v)", hasKey, tc.wantKeyEnv, p.ExtraEnv)
			}
		})
	}
}
