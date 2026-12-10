package cli

import (
	"context"
	"path/filepath"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/claude"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/mcode"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/minimax"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/testfake"
)

// isolateHome points the home directory at an empty temp dir, so the standard
// installation folders of the adapters (for example ~/.minimax-code/bin) do not
// make a binary look installed on the machine that runs the tests.
func isolateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}

// withoutBinaries makes every CLI binary look absent: an empty PATH and an
// empty home directory.
func withoutBinaries(t *testing.T) {
	t.Helper()
	isolateHome(t)
	t.Setenv("PATH", t.TempDir())
}

// withFakeBinaries creates fake executables in a temp dir and sets PATH. The
// home directory is isolated too, so only the fake binaries exist.
func withFakeBinaries(t *testing.T, binaries ...string) {
	t.Helper()
	isolateHome(t)
	dir := t.TempDir()
	for _, bin := range binaries {
		testfake.Install(t, dir, bin, testfake.Spec{})
	}
	t.Setenv("PATH", dir)
}

func TestBuildAvailableProvidersMiniMaxModes(t *testing.T) {
	tests := []struct {
		name             string
		savedMode        string
		mcodeInstalled   bool
		key              string
		wantMiniMax      bool
		wantHTTPAdapter  bool
		wantMCodeWrapped bool
		wantAlwaysMCode  bool
	}{
		{
			name:             "cli mode with binary and no key registers minimax as wrapped mcode",
			savedMode:        "cli",
			mcodeInstalled:   true,
			key:              "",
			wantMiniMax:      true,
			wantMCodeWrapped: true,
			wantAlwaysMCode:  true,
		},
		{
			name:            "api mode with key registers minimax as HTTP adapter",
			savedMode:       "api",
			mcodeInstalled:  false,
			key:             "minimax-api-key",
			wantMiniMax:     true,
			wantHTTPAdapter: true,
			wantAlwaysMCode: false,
		},
		{
			name:            "api mode without key does not register minimax",
			savedMode:       "api",
			mcodeInstalled:  false,
			key:             "",
			wantMiniMax:     false,
			wantAlwaysMCode: false,
		},
		{
			name:            "cli mode without binary does not register minimax",
			savedMode:       "cli",
			mcodeInstalled:  false,
			key:             "",
			wantMiniMax:     false,
			wantAlwaysMCode: false,
		},
		{
			name:             "unset mode with binary and key defaults to cli (S5)",
			savedMode:        "",
			mcodeInstalled:   true,
			key:              "minimax-api-key",
			wantMiniMax:      true,
			wantMCodeWrapped: true,
			wantAlwaysMCode:  true,
		},
		{
			name:            "unset mode without binary and with key falls back to api",
			savedMode:       "",
			mcodeInstalled:  false,
			key:             "minimax-api-key",
			wantMiniMax:     true,
			wantHTTPAdapter: true,
			wantAlwaysMCode: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.mcodeInstalled {
				withFakeBinaries(t, "mcode")
			} else {
				withoutBinaries(t)
			}
			cfg := probeSvc(t, governance.ProviderMiniMax, tc.key)
			if tc.savedMode != "" {
				if err := cfg.SetProviderMode(context.Background(), governance.ProviderMiniMax, tc.savedMode); err != nil {
					t.Fatalf("set provider mode: %v", err)
				}
			}

			providers := BuildAvailableProviders(cfg)
			mm := findProvider(providers, "minimax")
			if (mm != nil) != tc.wantMiniMax {
				t.Fatalf("minimax provider = %v, want %v", mm != nil, tc.wantMiniMax)
			}
			if tc.wantHTTPAdapter {
				if _, ok := mm.(*minimax.Provider); !ok {
					t.Errorf("expected minimax to be *minimax.Provider (HTTP), got %T", mm)
				}
			}
			if tc.wantMCodeWrapped {
				np, ok := mm.(*namedProvider)
				if !ok {
					t.Fatalf("expected minimax to be *namedProvider wrapping mcode, got %T", mm)
				}
				if _, ok := np.inner.(*mcode.Provider); !ok {
					t.Errorf("expected inner provider to be *mcode.Provider, got %T", np.inner)
				}
			}

			// Verify mcode under its own name
			mc := findProvider(providers, "mcode")
			if (mc != nil) != tc.wantAlwaysMCode {
				t.Errorf("mcode provider under its own name = %v, want %v", mc != nil, tc.wantAlwaysMCode)
			}
		})
	}
}

func TestBuildAvailableProvidersClaudeModesAndUnsetDefaults(t *testing.T) {
	tests := []struct {
		name            string
		savedMode       string
		claudeInstalled bool
		key             string
		wantClaude      bool
		wantKeyEnv      bool
	}{
		{
			name:            "unset mode with binary and key defaults to cli without key in env (S3, S5)",
			savedMode:       "",
			claudeInstalled: true,
			key:             "sk-ant-123",
			wantClaude:      true,
			wantKeyEnv:      false,
		},
		{
			name:            "unset mode without binary and with key falls back to api with key",
			savedMode:       "",
			claudeInstalled: false,
			key:             "sk-ant-123",
			wantClaude:      true,
			wantKeyEnv:      true,
		},
		{
			name:            "saved api mode with key and binary uses api with key",
			savedMode:       "api",
			claudeInstalled: true,
			key:             "sk-ant-123",
			wantClaude:      true,
			wantKeyEnv:      true,
		},
		{
			name:            "saved cli mode with key and binary uses cli without key in env",
			savedMode:       "cli",
			claudeInstalled: true,
			key:             "sk-ant-123",
			wantClaude:      true,
			wantKeyEnv:      false,
		},
		{
			name:            "saved api mode without key is not registered",
			savedMode:       "api",
			claudeInstalled: true,
			key:             "",
			wantClaude:      false,
			wantKeyEnv:      false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.claudeInstalled {
				withFakeBinaries(t, "claude")
			} else {
				withoutBinaries(t)
			}
			cfg := probeSvc(t, governance.ProviderClaude, tc.key)
			if tc.savedMode != "" {
				if err := cfg.SetProviderMode(context.Background(), governance.ProviderClaude, tc.savedMode); err != nil {
					t.Fatalf("set provider mode: %v", err)
				}
			}

			providers := BuildAvailableProviders(cfg)
			cl := findProvider(providers, "claude")
			if (cl != nil) != tc.wantClaude {
				t.Fatalf("claude provider = %v, want %v", cl != nil, tc.wantClaude)
			}
			if cl == nil {
				return
			}
			p, ok := cl.(*claude.Provider)
			if !ok {
				t.Fatalf("expected *claude.Provider, got %T", cl)
			}
			hasKey := len(p.ExtraEnv) > 0
			if hasKey != tc.wantKeyEnv {
				t.Errorf("carries key = %v, want %v (ExtraEnv: %v)", hasKey, tc.wantKeyEnv, p.ExtraEnv)
			}
		})
	}
}

// writeExecutable creates a fake executable named name inside dir, creating
// its folders.
func writeExecutable(t *testing.T, dir, name string) string {
	t.Helper()
	return testfake.Install(t, dir, name, testfake.Spec{})
}

// mcode installed only in the standard folder of the home directory, outside
// PATH, is still installed: the runtime asks the adapter that will run it (M1).
func TestBuildAvailableProvidersFindsMCodeOutsidePATH(t *testing.T) {
	home := isolateHome(t)
	t.Setenv("PATH", t.TempDir())
	writeExecutable(t, filepath.Join(home, ".minimax-code", "bin"), "mcode")

	cfg := probeSvc(t, governance.ProviderMiniMax, "")
	if err := cfg.SetProviderMode(context.Background(), governance.ProviderMiniMax, "cli"); err != nil {
		t.Fatalf("set provider mode: %v", err)
	}

	mm := findProvider(BuildAvailableProviders(cfg), "minimax")
	if mm == nil {
		t.Fatal("minimax was not registered although mcode is installed in the home directory")
	}
	np, ok := mm.(*namedProvider)
	if !ok {
		t.Fatalf("minimax = %T, want *namedProvider wrapping mcode", mm)
	}
	if _, ok := np.inner.(*mcode.Provider); !ok {
		t.Errorf("inner provider = %T, want *mcode.Provider", np.inner)
	}
}
