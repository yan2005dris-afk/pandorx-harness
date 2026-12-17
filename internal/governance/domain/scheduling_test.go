package domain

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSchedulingConfigDefaultsReproduceCurrentBehavior(t *testing.T) {
	defaults := DefaultSchedulingConfig()
	if defaults.GlobalLimit != 0 || len(defaults.ProviderLimits) != 0 || len(defaults.ModelLimits) != 0 {
		t.Fatalf("defaults impose limits nobody configured: %+v", defaults)
	}
	if defaults.FallbackMode != SchedulingFallbackOff {
		t.Fatalf("fallback mode = %q, want %q", defaults.FallbackMode, SchedulingFallbackOff)
	}
	aging, cap, jitter, err := defaults.Durations()
	if err != nil {
		t.Fatal(err)
	}
	if aging != 15*time.Minute || cap != 15*time.Minute || jitter != 30*time.Second {
		t.Fatalf("duration defaults = %s/%s/%s", aging, cap, jitter)
	}
}

func TestResolveSchedulingConfigLayersWorkspaceOverMachine(t *testing.T) {
	machine := &SchedulingConfig{GlobalLimit: 2, ProviderLimits: map[string]int{"claude": 1, "gemini": 2}, RetryAfterCap: "10m"}
	workspace := &SchedulingConfig{ProviderLimits: map[string]int{"gemini": 1}, FallbackMode: SchedulingFallbackExplicit}
	effective, source, err := ResolveSchedulingConfig(machine, workspace)
	if err != nil {
		t.Fatal(err)
	}
	if source != SchedulingSourceWorkspace {
		t.Fatalf("source = %q, want %q", source, SchedulingSourceWorkspace)
	}
	if effective.GlobalLimit != 2 || effective.ProviderLimits["claude"] != 1 || effective.ProviderLimits["gemini"] != 1 {
		t.Fatalf("limits = %+v, want machine global/claude and workspace gemini", effective)
	}
	if effective.RetryAfterCap != "10m" || effective.PriorityAgingWait != "15m" {
		t.Fatalf("durations = cap %q aging %q, want inherited machine cap and default aging", effective.RetryAfterCap, effective.PriorityAgingWait)
	}
	if effective.FallbackMode != SchedulingFallbackExplicit {
		t.Fatalf("fallback mode = %q, want the workspace value", effective.FallbackMode)
	}

	plain, source, err := ResolveSchedulingConfig(nil, nil)
	if err != nil || source != SchedulingSourceDefault || plain.GlobalLimit != 0 || plain.FallbackMode != SchedulingFallbackOff {
		t.Fatalf("default resolution = %+v source=%q err=%v", plain, source, err)
	}
}

func TestSchedulingConfigValidation(t *testing.T) {
	cases := []struct {
		name string
		cfg  SchedulingConfig
		want string
	}{
		{"defaults", DefaultSchedulingConfig(), ""},
		{"negative global", SchedulingConfig{GlobalLimit: -1}, "global_limit"},
		{"negative provider limit", SchedulingConfig{ProviderLimits: map[string]int{"claude": -1}}, "provider_limits"},
		{"empty provider", SchedulingConfig{ProviderLimits: map[string]int{"": 1}}, "empty scope"},
		{"bad duration", SchedulingConfig{RetryAfterCap: "soon"}, "retry_after_cap"},
		{"negative duration", SchedulingConfig{PriorityAgingWait: "-5m"}, "negative"},
		{"bad fallback", SchedulingConfig{FallbackMode: "always"}, "fallback_mode"},
		{"valid fallback chain", SchedulingConfig{FallbackMode: SchedulingFallbackExplicit, FallbackChains: map[string][]string{"implementer": {"claude", "codex/gpt-5"}}}, ""},
		{"fallback without adapter", SchedulingConfig{FallbackChains: map[string][]string{"implementer": {"ghost"}}}, "no run_flow adapter"},
		{"dangling fallback model", SchedulingConfig{FallbackChains: map[string][]string{"implementer": {"claude/"}}}, "provider or provider/model"},
		{"repeated fallback provider", SchedulingConfig{FallbackChains: map[string][]string{"implementer": {"claude", "claude/x"}}}, "repeats"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.Validate()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestSchedulingConfigFingerprintIsStableAcrossMapOrder(t *testing.T) {
	a := SchedulingConfig{ProviderLimits: map[string]int{"claude": 1, "gemini": 2}}
	b := SchedulingConfig{ProviderLimits: map[string]int{"gemini": 2, "claude": 1}}
	if a.Fingerprint() != b.Fingerprint() {
		t.Fatalf("fingerprints differ by map order: %s vs %s", a.Fingerprint(), b.Fingerprint())
	}
	if !strings.HasPrefix(a.Fingerprint(), "sha256:") {
		t.Fatalf("fingerprint = %q, want a sha256 prefix", a.Fingerprint())
	}
	changed := a
	changed.GlobalLimit = 1
	if changed.Fingerprint() == a.Fingerprint() {
		t.Fatal("a changed section kept the same fingerprint")
	}
}

func TestConfigSchedulingJSONRoundTrip(t *testing.T) {
	cfg := NewConfig()
	cfg.Scheduling = &SchedulingConfig{GlobalLimit: 3, ProviderLimits: map[string]int{"claude": 1}}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Config
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Scheduling == nil || decoded.Scheduling.GlobalLimit != 3 || decoded.Scheduling.ProviderLimits["claude"] != 1 {
		t.Fatalf("round trip lost scheduling: %+v", decoded.Scheduling)
	}
	// A configuration without the section keeps it absent, so defaults are
	// applied at resolution and never persisted by accident.
	plain, err := json.Marshal(NewConfig())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plain), `"scheduling"`) {
		t.Fatalf("absent scheduling was serialized: %s", plain)
	}
}
