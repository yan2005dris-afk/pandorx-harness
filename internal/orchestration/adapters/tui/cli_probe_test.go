package tui

import (
	"path/filepath"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/testfake"
)

// writeFakeBinary creates a fake executable named name inside dir, creating
// its folders.
func writeFakeBinary(t *testing.T, dir, name string) string {
	t.Helper()
	return testfake.Install(t, dir, name, testfake.Spec{})
}

// The badge asks the same question the runtime adapter asks: mcode and opencode
// installed only in their standard home folder, outside PATH, are installed.
func TestDefaultCLIInstalledUsesTheResolutionOfTheAdapter(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		binary   string // path relative to the home directory
		want     bool
	}{
		{name: "mcode in its home folder", provider: governance.ProviderMiniMax, binary: filepath.Join(".minimax-code", "bin", "mcode"), want: true},
		{name: "mcode absent", provider: governance.ProviderMiniMax, want: false},
		{name: "opencode in its home folder", provider: governance.ProviderOpenCode, binary: filepath.Join(".opencode", "bin", "opencode"), want: true},
		{name: "opencode absent", provider: governance.ProviderOpenCode, want: false},
		{name: "junie in its local bin folder", provider: governance.ProviderJunie, binary: filepath.Join(".local", "bin", "junie"), want: true},
		{name: "junie absent", provider: governance.ProviderJunie, want: false},
		{name: "a provider with no CLI is never installed", provider: "unknown", want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("PATH", t.TempDir())
			if tc.binary != "" {
				writeFakeBinary(t, filepath.Join(home, filepath.Dir(tc.binary)), filepath.Base(tc.binary))
			}
			if got := defaultCLIInstalled(tc.provider); got != tc.want {
				t.Errorf("defaultCLIInstalled(%q) = %v, want %v", tc.provider, got, tc.want)
			}
		})
	}
}

// Providers resolved in PATH keep that behavior.
func TestDefaultCLIInstalledLooksUpTheRestInPATH(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if defaultCLIInstalled(governance.ProviderClaude) {
		t.Fatal("claude reported installed with an empty PATH")
	}
	writeFakeBinary(t, dir, "claude")
	if !defaultCLIInstalled(governance.ProviderClaude) {
		t.Error("claude reported absent although it is in PATH")
	}
}
