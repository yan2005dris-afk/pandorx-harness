package run_flow_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/antigravity"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/claude"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/minimax"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// TestRequiredCapabilitiesAreValidatedAgainstAdapter is S6.
func TestRequiredCapabilitiesAreValidatedAgainstAdapter(t *testing.T) {
	if err := run_flow.ValidateRequiredCapabilities(claude.New(), []string{"live_output", "capability_records"}); err != nil {
		t.Fatalf("claude: %v", err)
	}
	err := run_flow.ValidateRequiredCapabilities(minimax.NewProvider(""), []string{"live_output"})
	var unavailable *run_flow.CapabilityUnavailableError
	if !errors.As(err, &unavailable) || unavailable.Code() != run_flow.ProviderCapabilityUnavailable {
		t.Fatalf("minimax error = %v, want %s", err, run_flow.ProviderCapabilityUnavailable)
	}
}

// TestResolveStepFailoverValidatesDeclaredChain is S5: opt-in, declared and
// capability-compatible candidates only, strict model by default.
func TestResolveStepFailoverValidatesDeclaredChain(t *testing.T) {
	providers := []run_flow.Provider{claude.New(), minimax.NewProvider(""), antigravity.New()}
	policy := func(chain ...string) governance.SchedulingConfig {
		return governance.SchedulingConfig{FallbackMode: governance.SchedulingFallbackExplicit, FallbackChains: map[string][]string{"implementer": chain}}
	}
	strategy, err := run_flow.ResolveStepFailover(governance.DefaultSchedulingConfig(), "implementer", "claude", providers, nil, false)
	if _, strict := strategy.(run_flow.StrictFailoverStrategy); err != nil || !strict {
		t.Fatalf("off = %T, %v; want strict", strategy, err)
	}
	if _, err := run_flow.ResolveStepFailover(policy("minimax/large"), "implementer", "claude", providers, nil, false); err == nil || !strings.Contains(err.Error(), "allow_model_override") {
		t.Fatalf("model without override: err = %v", err)
	}
	if _, err := run_flow.ResolveStepFailover(policy("minimax"), "implementer", "claude", providers, []string{"live_output"}, false); err == nil || !strings.Contains(err.Error(), run_flow.ProviderCapabilityUnavailable) {
		t.Fatalf("capability: err = %v", err)
	}
	if _, err := run_flow.ResolveStepFailover(policy("ghost"), "implementer", "claude", providers, nil, false); err == nil {
		t.Fatal("an undeclared candidate must be rejected")
	}
	strategy, err = run_flow.ResolveStepFailover(policy("antigravity"), "implementer", "claude", providers, []string{"session_continuity"}, false)
	if _, explicit := strategy.(*run_flow.ExplicitFailoverStrategy); err != nil || !explicit {
		t.Fatalf("valid chain = %T, %v; want explicit", strategy, err)
	}
}

// TestExplicitFailoverRejectsCandidateWithoutCapability is A41.2: a declared
// chain is validated against the requirement before any candidate is used.
// The adapters are fakes, so the test fixes the path and not a real CLI.
func TestExplicitFailoverRejectsCandidateWithoutCapability(t *testing.T) {
	live := run_flow.ProviderCapabilitySet{LiveOutput: true}
	none := run_flow.ProviderCapabilitySet{}
	providers := []run_flow.Provider{
		&scriptedProvider{name: "worker", capabilities: &live},
		&scriptedProvider{name: "weak", capabilities: &none},
	}
	policy := governance.SchedulingConfig{
		FallbackMode:   governance.SchedulingFallbackExplicit,
		FallbackChains: map[string][]string{"implementer": {"weak"}},
	}
	_, err := run_flow.ResolveStepFailover(policy, "implementer", "worker", providers, []string{run_flow.ProviderCapabilityLiveOutput}, false)
	if err == nil || !strings.Contains(err.Error(), run_flow.ProviderCapabilityUnavailable) {
		t.Fatalf("ResolveStepFailover = %v, want %s naming the candidate", err, run_flow.ProviderCapabilityUnavailable)
	}
}

// TestExplicitFailoverPicksCapableCandidate is A41.2: a candidate that
// satisfies the requirement is the one the strategy rotates to.
func TestExplicitFailoverPicksCapableCandidate(t *testing.T) {
	live := run_flow.ProviderCapabilitySet{LiveOutput: true}
	providers := []run_flow.Provider{
		&scriptedProvider{name: "worker", capabilities: &live},
		&scriptedProvider{name: "strong", capabilities: &live},
	}
	policy := governance.SchedulingConfig{
		FallbackMode:   governance.SchedulingFallbackExplicit,
		FallbackChains: map[string][]string{"implementer": {"strong"}},
	}
	strategy, err := run_flow.ResolveStepFailover(policy, "implementer", "worker", providers, []string{run_flow.ProviderCapabilityLiveOutput}, false)
	if err != nil {
		t.Fatalf("ResolveStepFailover: %v", err)
	}
	next, ok := strategy.NextCandidate(context.Background(), "implementer",
		orchestration.ProviderRef{Name: "worker", Provider: "worker", Model: "a-model"}, nil,
		&run_flow.ProviderRateLimit{Provider: "worker", Model: "a-model", BeforeEffect: true})
	if !ok || next.Provider != "strong" {
		t.Fatalf("NextCandidate = %+v ok=%v, want the capable candidate strong", next, ok)
	}
}

// TestExplicitFailoverRotatesOnTypedSignalOnly is S5: typed signal only, one
// pass over the chain, strict model, reported decision.
func TestExplicitFailoverRotatesOnTypedSignalOnly(t *testing.T) {
	ctx := context.Background()
	current := orchestration.ProviderRef{Name: "worker", Provider: "claude", Model: "sonnet"}
	typed := &run_flow.ProviderRateLimit{Provider: "claude", Model: "sonnet", BeforeEffect: true}
	strategy := run_flow.NewExplicitFailoverStrategy([]run_flow.FallbackCandidate{{Provider: "minimax"}}, false)
	if strategy.IsQuotaExhausted(errors.New("HTTP 429 rate limit"), run_flow.ProviderResponse{}) {
		t.Fatal("plain text must not trigger fallback")
	}
	if !strategy.IsQuotaExhausted(typed, run_flow.ProviderResponse{}) {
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
	if _, ok := run_flow.NewExplicitFailoverStrategy([]run_flow.FallbackCandidate{{Provider: "minimax", Model: "large"}}, false).
		NextCandidate(ctx, "implementer", current, nil, typed); ok {
		t.Fatal("a model candidate must be skipped when overrides are disabled")
	}
}
