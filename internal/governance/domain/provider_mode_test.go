package domain_test

import (
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func TestEffectiveMode(t *testing.T) {
	tests := []struct {
		name      string
		saved     string
		hasCLI    bool
		available []string
		want      string
	}{
		{
			name:      "saved valid cli mode",
			saved:     "cli",
			hasCLI:    true,
			available: []string{"cli", "api"},
			want:      "cli",
		},
		{
			name:      "saved valid api mode",
			saved:     "api",
			hasCLI:    true,
			available: []string{"cli", "api"},
			want:      "api",
		},
		{
			name:      "saved mode not in available with cli installed falls back to cli",
			saved:     "custom",
			hasCLI:    true,
			available: []string{"cli", "api"},
			want:      "cli",
		},
		{
			name:      "saved mode not in available without cli falls back to api",
			saved:     "custom",
			hasCLI:    false,
			available: []string{"api"},
			want:      "api",
		},
		{
			name:      "unsaved mode with cli installed defaults to cli",
			saved:     "",
			hasCLI:    true,
			available: []string{"cli", "api"},
			want:      "cli",
		},
		{
			name:      "unsaved mode without cli falls back to api",
			saved:     "",
			hasCLI:    false,
			available: []string{"api"},
			want:      "api",
		},
		{
			name:      "saved cli mode but cli not available falls back to api",
			saved:     "cli",
			hasCLI:    false,
			available: []string{"api"},
			want:      "api",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := governance.EffectiveMode(tc.saved, tc.hasCLI, tc.available)
			if got != tc.want {
				t.Errorf("EffectiveMode(%q, %v, %v) = %q; want %q", tc.saved, tc.hasCLI, tc.available, got, tc.want)
			}
		})
	}
}

func TestCLIBinaryFor(t *testing.T) {
	expected := map[string]string{
		"claude":   "claude",
		"openai":   "codex",
		"minimax":  "mcode",
		"gemini":   "agy",
		"opencode": "opencode",
	}

	for provider, wantBinary := range expected {
		if got := governance.CLIBinaryFor[provider]; got != wantBinary {
			t.Errorf("governance.CLIBinaryFor[%q] = %q; want %q", provider, got, wantBinary)
		}
	}
}
