package domain

import "testing"

// TestSchedulingPolicyLimits pins the claim-side scope rules: zero means
// unlimited, qualified and bare model keys both match, and the strictest wins.
func TestSchedulingPolicyLimits(t *testing.T) {
	var unlimited SchedulingPolicy
	if unlimited.HasCapacityLimits() || unlimited.GlobalSaturated(9) || unlimited.ProviderSaturated("claude", 9) || unlimited.ModelSaturated("claude", "opus", 9) {
		t.Fatal("the zero policy must impose no limits")
	}
	policy := SchedulingPolicy{
		GlobalLimit:    5,
		ProviderLimits: map[string]int{"claude": 1},
		ModelLimits:    map[string]int{"claude/opus": 1, "sonnet": 2},
	}
	if !policy.HasCapacityLimits() || !policy.GlobalSaturated(5) || policy.GlobalSaturated(4) {
		t.Fatal("global limit mismatch")
	}
	if !policy.ProviderSaturated("claude", 1) || policy.ProviderSaturated("gemini", 99) || policy.ProviderSaturated("", 99) {
		t.Fatal("provider limit mismatch")
	}
	if !policy.ModelSaturated("claude", "opus", 1) || !policy.ModelSaturated("any", "sonnet", 2) || policy.ModelSaturated("claude", "haiku", 99) {
		t.Fatal("model limit mismatch")
	}
	if got := (SchedulingPolicy{ModelLimits: map[string]int{"claude/opus": 3, "opus": 1}}).ModelLimit("claude", "opus"); got != 1 {
		t.Fatalf("strictest model limit = %d, want 1", got)
	}
}
