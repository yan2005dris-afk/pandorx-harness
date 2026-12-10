package domain

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestDefaultNativeRoleModels(t *testing.T) {
	got := DefaultNativeRoleModels()
	want := map[string]string{
		"researcher":   NativeTierLite,
		"implementer":  NativeTierFast,
		"reviewer":     NativeTierReasoning,
		"orchestrator": NativeTierInherit,
	}
	if !maps.Equal(got, want) {
		t.Fatalf("DefaultNativeRoleModels() = %v, want %v", got, want)
	}
	got["researcher"] = "mutated"
	if DefaultNativeRoleModels()["researcher"] != NativeTierLite {
		t.Fatal("DefaultNativeRoleModels must return a fresh map")
	}
}

func TestResolveNativeModel(t *testing.T) {
	tests := []struct {
		name        string
		agentID     string
		tierOrModel string
		want        string
	}{
		{"antigravity lite", "antigravity", NativeTierLite, "flash_lite"},
		{"antigravity fast", "antigravity", NativeTierFast, "flash"},
		{"antigravity reasoning", "antigravity", NativeTierReasoning, "pro"},
		{"antigravity inherit", "antigravity", NativeTierInherit, "inherit"},
		{"antigravity explicit model", "antigravity", "gemini-2.5-pro", "gemini-2.5-pro"},

		{"claude lite", "claude", NativeTierLite, "haiku"},
		{"claude fast", "claude", NativeTierFast, "sonnet"},
		{"claude reasoning", "claude", NativeTierReasoning, "opus"},
		{"claude inherit", "claude", NativeTierInherit, "inherit"},
		{"claude-code alias fast", "claude-code", NativeTierFast, "sonnet"},
		{"claude explicit model", "claude", "claude-sonnet-4-6", "claude-sonnet-4-6"},

		{"codex tier passthrough", "codex", NativeTierReasoning, "reasoning"},
		{"codex explicit model", "codex", "gpt-5.4", "gpt-5.4"},
		{"opencode tier passthrough", "opencode", NativeTierFast, "fast"},
		{"junie tier passthrough", "junie", NativeTierLite, "lite"},
		{"default unknown agent", "custom-agent", NativeTierFast, "fast"},

		{"case and whitespace normalized", "  CLAUDE ", "  FAST ", "sonnet"},
		{"empty tier", "claude", "   ", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ResolveNativeModel(tt.agentID, tt.tierOrModel); got != tt.want {
				t.Fatalf("ResolveNativeModel(%q, %q) = %q, want %q", tt.agentID, tt.tierOrModel, got, tt.want)
			}
		})
	}
}

func TestConfigNativeRoleModelsPersistenceAndValidation(t *testing.T) {
	cfg := NewConfig()
	if err := cfg.SetNativeRoleModels(map[string]string{
		"researcher":  "fast",
		"implementer": "reasoning",
	}); err != nil {
		t.Fatalf("SetNativeRoleModels: %v", err)
	}

	eff := cfg.EffectiveNativeRoleModels()
	if eff["researcher"] != "fast" || eff["implementer"] != "reasoning" ||
		eff["reviewer"] != "reasoning" || eff["orchestrator"] != "inherit" {
		t.Fatalf("EffectiveNativeRoleModels = %v", eff)
	}

	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"native_role_models"`) {
		t.Fatalf("expected native_role_models JSON field, got %s", data)
	}

	var decoded Config
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.EffectiveNativeRoleModels()["researcher"] != "fast" {
		t.Fatalf("decoded EffectiveNativeRoleModels = %v", decoded.EffectiveNativeRoleModels())
	}

	if err := cfg.SetNativeRoleModels(map[string]string{"": "fast"}); err == nil {
		t.Fatal("expected error for empty role name")
	}
	if err := cfg.SetNativeRoleModels(map[string]string{"researcher": "bad\nline"}); err == nil {
		t.Fatal("expected error for newline in value")
	}

	if err := cfg.SetNativeRoleModels(nil); err != nil {
		t.Fatal(err)
	}
	if cfg.NativeRoleModels != nil {
		t.Fatalf("expected nil map after clearing, got %v", cfg.NativeRoleModels)
	}
}

func TestRenderNativeRoleModelsSection(t *testing.T) {
	tests := []struct {
		name      string
		agentID   string
		overrides map[string]string
		wants     []string
	}{
		{
			name:    "antigravity defaults",
			agentID: "antigravity",
			wants: []string{
				"## Modelos por Rol para Subagentes Nativos",
				"| researcher | `lite` | `flash_lite` |",
				"| implementer | `fast` | `flash` |",
				"| reviewer | `reasoning` | `pro` |",
				"| orchestrator | `inherit` | `inherit` |",
			},
		},
		{
			name:      "claude with override",
			agentID:   "claude",
			overrides: map[string]string{"researcher": "reasoning"},
			wants: []string{
				"## Modelos por Rol para Subagentes Nativos",
				"| researcher | `reasoning` | `opus` |",
				"| implementer | `fast` | `sonnet` |",
				"| reviewer | `reasoning` | `opus` |",
				"| orchestrator | `inherit` | `inherit` |",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RenderNativeRoleModelsSection(tt.agentID, tt.overrides)
			for _, want := range tt.wants {
				if !strings.Contains(got, want) {
					t.Fatalf("section missing %q:\n%s", want, got)
				}
			}
		})
	}
}

func TestNativeProviderRoleModelsAndResolve(t *testing.T) {
	if !slices.Equal(NativeSubagentRoles, []string{"researcher", "implementer", "reviewer"}) {
		t.Fatalf("NativeSubagentRoles = %v", NativeSubagentRoles)
	}

	cfg := NewConfig()
	if err := cfg.SetNativeProviderRoleModel("  Antigravity ", " Implementer ", "gemini-3.8-flash-medium"); err != nil {
		t.Fatalf("SetNativeProviderRoleModel: %v", err)
	}
	if err := cfg.SetNativeProviderRoleModel("claude", "researcher", NativeTierFast); err != nil {
		t.Fatalf("SetNativeProviderRoleModel claude: %v", err)
	}

	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"native_provider_role_models"`) {
		t.Fatalf("expected native_provider_role_models JSON field, got %s", data)
	}
	var decoded Config
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name        string
		agentID     string
		role        string
		globalTiers map[string]string
		want        string
	}{
		{
			name:    "antigravity explicit model overrides default",
			agentID: "antigravity",
			role:    "implementer",
			want:    "gemini-3.8-flash-medium",
		},
		{
			name:        "antigravity unset role falls back to global tier",
			agentID:     "antigravity",
			role:        "researcher",
			globalTiers: map[string]string{"researcher": NativeTierReasoning},
			want:        "pro",
		},
		{
			name:    "antigravity unset role falls back to default",
			agentID: "antigravity",
			role:    "reviewer",
			want:    "pro",
		},
		{
			name:    "claude tier alias in per-provider resolves to sonnet",
			agentID: "claude",
			role:    "researcher",
			want:    "sonnet",
		},
		{
			name:    "claude-code alias reads claude per-provider override",
			agentID: "claude-code",
			role:    "researcher",
			want:    "sonnet",
		},
		{
			name:    "codex falls back to default tier",
			agentID: "codex",
			role:    "implementer",
			want:    NativeTierFast,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ResolveProviderNativeModel(tt.agentID, tt.role, decoded.NativeProviderRoleModels, tt.globalTiers)
			if got != tt.want {
				t.Fatalf("ResolveProviderNativeModel(%q, %q) = %q, want %q", tt.agentID, tt.role, got, tt.want)
			}
		})
	}

	// Clearing removes empty inner and outer maps.
	if err := cfg.SetNativeProviderRoleModel("antigravity", "implementer", ""); err != nil {
		t.Fatal(err)
	}
	if err := cfg.SetNativeProviderRoleModel("claude", "researcher", ""); err != nil {
		t.Fatal(err)
	}
	if cfg.NativeProviderRoleModels != nil {
		t.Fatalf("expected nil map after clearing all entries, got %v", cfg.NativeProviderRoleModels)
	}

	// Validation errors.
	if err := cfg.SetNativeProviderRoleModel("", "researcher", "flash"); err == nil {
		t.Fatal("expected error for empty provider")
	}
	if err := cfg.SetNativeProviderRoleModel("claude", "orchestrator", "opus"); err == nil {
		t.Fatal("expected error for non-subagent role")
	}
	if err := cfg.SetNativeProviderRoleModel("claude", "researcher", "bad\nmodel"); err == nil {
		t.Fatal("expected error for newline in model")
	}
}

func TestRenderNativeRoleModelsSectionForProvider(t *testing.T) {
	perProvider := map[string]map[string]string{
		"antigravity": {
			"implementer": "gemini-3.8-flash-medium",
		},
	}
	globalTiers := map[string]string{
		"researcher": NativeTierFast,
	}
	got := RenderNativeRoleModelsSectionForProvider("antigravity", perProvider, globalTiers)
	for _, want := range []string{
		"| researcher | `fast` | `flash` |",
		"| implementer | `gemini-3.8-flash-medium` | `gemini-3.8-flash-medium` |",
		"| reviewer | `reasoning` | `pro` |",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("section missing %q:\n%s", want, got)
		}
	}
}
