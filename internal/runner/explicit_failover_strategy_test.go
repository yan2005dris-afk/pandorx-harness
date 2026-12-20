package runner_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/config"
	"github.com/yan2005dris-afk/pandorx/internal/provider/antigravity"
	"github.com/yan2005dris-afk/pandorx/internal/provider/claude"
	"github.com/yan2005dris-afk/pandorx/internal/provider/minimax"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

// TestRequiredCapabilitiesAreValidatedAgainstAdapter is S6.
func TestRequiredCapabilitiesAreValidatedAgainstAdapter(t *testing.T) {
	if err := runner.ValidateRequiredCapabilities(claude.New(), []string{"live_output", "capability_records"}); err != nil {
		t.Fatalf("claude: %v", err)
	}
	err := runner.ValidateRequiredCapabilities(minimax.NewProvider(""), []string{"live_output"})
	var unavailable *runner.CapabilityUnavailableError
	if !errors.As(err, &unavailable) || unavailable.Code() != runner.ProviderCapabilityUnavailable {
		t.Fatalf("minimax error = %v, want %s", err, runner.ProviderCapabilityUnavailable)
	}
}

// TestResolveStepFailoverValidatesDeclaredChain is S5: opt-in, declared and
// capability-compatible candidates only, strict model by default.
func TestResolveStepFailoverValidatesDeclaredChain(t *testing.T) {
	providers := []runner.Provider{claude.New(), minimax.NewProvider(""), antigravity.New()}
	policy := func(chain ...string) config.SchedulingConfig {
		return config.SchedulingConfig{FallbackMode: config.SchedulingFallbackExplicit, FallbackChains: map[string][]string{"implementer": chain}}
	}
	strategy, err := runner.ResolveStepFailover(config.DefaultSchedulingConfig(), "implementer", "claude", providers, nil, false)
	if _, strict := strategy.(runner.StrictFailoverStrategy); err != nil || !strict {
		t.Fatalf("off = %T, %v; want strict", strategy, err)
	}
	if _, err := runner.ResolveStepFailover(policy("minimax/large"), "implementer", "claude", providers, nil, false); err == nil || !strings.Contains(err.Error(), "allow_model_override") {
		t.Fatalf("model without override: err = %v", err)
	}
	if _, err := runner.ResolveStepFailover(policy("minimax"), "implementer", "claude", providers, []string{"live_output"}, false); err == nil || !strings.Contains(err.Error(), runner.ProviderCapabilityUnavailable) {
		t.Fatalf("capability: err = %v", err)
	}
	if _, err := runner.ResolveStepFailover(policy("ghost"), "implementer", "claude", providers, nil, false); err == nil {
		t.Fatal("an undeclared candidate must be rejected")
	}
	strategy, err = runner.ResolveStepFailover(policy("antigravity"), "implementer", "claude", providers, []string{"session_continuity"}, false)
	if _, explicit := strategy.(*runner.ExplicitFailoverStrategy); err != nil || !explicit {
		t.Fatalf("valid chain = %T, %v; want explicit", strategy, err)
	}
}

// TestExplicitFailoverRejectsCandidateWithoutCapability is A41.2: a declared
// chain is validated against the requirement before any candidate is used.
// The adapters are fakes, so the test fixes the path and not a real CLI.
func TestExplicitFailoverRejectsCandidateWithoutCapability(t *testing.T) {
	live := runner.ProviderCapabilitySet{LiveOutput: true}
	none := runner.ProviderCapabilitySet{}
	providers := []runner.Provider{
		&scriptedProvider{name: "worker", capabilities: &live},
		&scriptedProvider{name: "weak", capabilities: &none},
	}
	policy := config.SchedulingConfig{
		FallbackMode:   config.SchedulingFallbackExplicit,
		FallbackChains: map[string][]string{"implementer": {"weak"}},
	}
	_, err := runner.ResolveStepFailover(policy, "implementer", "worker", providers, []string{runner.ProviderCapabilityLiveOutput}, false)
	if err == nil || !strings.Contains(err.Error(), runner.ProviderCapabilityUnavailable) {
		t.Fatalf("ResolveStepFailover = %v, want %s naming the candidate", err, runner.ProviderCapabilityUnavailable)
	}
}

// TestExplicitFailoverPicksCapableCandidate is A41.2: a candidate that
// satisfies the requirement is the one the strategy rotates to.
func TestExplicitFailoverPicksCapableCandidate(t *testing.T) {
	live := runner.ProviderCapabilitySet{LiveOutput: true}
	providers := []runner.Provider{
		&scriptedProvider{name: "worker", capabilities: &live},
		&scriptedProvider{name: "strong", capabilities: &live},
	}
	policy := config.SchedulingConfig{
		FallbackMode:   config.SchedulingFallbackExplicit,
		FallbackChains: map[string][]string{"implementer": {"strong"}},
	}
	strategy, err := runner.ResolveStepFailover(policy, "implementer", "worker", providers, []string{runner.ProviderCapabilityLiveOutput}, false)
	if err != nil {
		t.Fatalf("ResolveStepFailover: %v", err)
	}
	next, ok := strategy.NextCandidate(context.Background(), "implementer",
		orchestration.ProviderRef{Name: "worker", Provider: "worker", Model: "a-model"}, nil,
		&runner.ProviderRateLimit{Provider: "worker", Model: "a-model", BeforeEffect: true})
	if !ok || next.Provider != "strong" {
		t.Fatalf("NextCandidate = %+v ok=%v, want the capable candidate strong", next, ok)
	}
}

// TestExplicitFailoverRotatesOnTypedSignalOnly is S5: typed signal only, one
// pass over the chain, strict model, reported decision.
func TestExplicitFailoverRotatesOnTypedSignalOnly(t *testing.T) {
	ctx := context.Background()
	current := orchestration.ProviderRef{Name: "worker", Provider: "claude", Model: "sonnet"}
	typed := &runner.ProviderRateLimit{Provider: "claude", Model: "sonnet", BeforeEffect: true}
	strategy := runner.NewExplicitFailoverStrategy([]runner.FallbackCandidate{{Provider: "minimax"}}, false)
	if strategy.IsQuotaExhausted(errors.New("HTTP 429 rate limit"), runner.ProviderResponse{}) {
		t.Fatal("plain text must not trigger fallback")
	}
	if !strategy.IsQuotaExhausted(typed, runner.ProviderResponse{}) {
		t.Fatal("a typed rate limit must trigger fallback")
	}
	next, ok := strategy.NextCandidate(ctx, "implementer", current, nil, typed)
	if !ok || next.Provider != "minimax" || next.Model != "sonnet" {
		t.Fatalf("next = %+v ok=%v; want minimax/sonnet", next, ok)
	}
	if decisions := strategy.Decisions(); len(decisions) != 1 || !strings.Contains(decisions[0], "claude -> minimax") {
		t.Fatalf("decisions = %v", decisions)
	}
	if _, ok := strategy.NextCandidate(ctx, "implementer", next, nil, typed); ok {
		t.Fatal("the chain must not cycle")
	}
	if _, ok := runner.NewExplicitFailoverStrategy([]runner.FallbackCandidate{{Provider: "minimax", Model: "large"}}, false).
		NextCandidate(ctx, "implementer", current, nil, typed); ok {
		t.Fatal("a model candidate must be skipped when overrides are disabled")
	}
}
