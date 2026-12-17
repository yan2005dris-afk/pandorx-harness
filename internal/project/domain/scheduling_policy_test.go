package domain

import (
	"testing"
	"time"
)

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

// TestPriorityAgingCutoff pins the pure anti-starvation rule with an injected
// clock: a positive wait promotes Jobs queued at or before now-wait, the
// boundary belongs to the urgent level, and a zero or negative wait disables
// promotion.
func TestPriorityAgingCutoff(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	for _, policy := range []SchedulingPolicy{{}, {PriorityAgingWait: -time.Minute}} {
		if policy.HasPriorityAging() || policy.HasSchedulingRules() {
			t.Fatalf("wait %v must disable aging", policy.PriorityAgingWait)
		}
		if _, ok := policy.StarvationCutoff(now); ok {
			t.Fatalf("wait %v returned a cutoff", policy.PriorityAgingWait)
		}
		if policy.Promoted(now.Add(-time.Hour), now) {
			t.Fatalf("wait %v promoted a job", policy.PriorityAgingWait)
		}
	}
	policy := SchedulingPolicy{PriorityAgingWait: 15 * time.Minute}
	if !policy.HasPriorityAging() || !policy.HasSchedulingRules() {
		t.Fatal("a positive wait must enable aging")
	}
	cutoff, ok := policy.StarvationCutoff(now)
	if !ok || !cutoff.Equal(now.Add(-15*time.Minute)) {
		t.Fatalf("cutoff = %v, %v; want %v", cutoff, ok, now.Add(-15*time.Minute))
	}
	if !policy.Promoted(cutoff, now) || !policy.Promoted(cutoff.Add(-time.Second), now) {
		t.Fatal("jobs at or before the cutoff must be promoted")
	}
	if policy.Promoted(cutoff.Add(time.Nanosecond), now) {
		t.Fatal("a job queued after the cutoff must not be promoted")
	}
	if policy.Promoted(time.Time{}, now) {
		t.Fatal("a zero queue time must not be promoted")
	}
}
