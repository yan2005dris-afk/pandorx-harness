package run_flow

import (
	"context"
	"errors"
	"fmt"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// FallbackCandidate is one declared provider of an explicit fallback chain.
type FallbackCandidate struct {
	Provider string
	Model    string
}

// ResolveStepFailover returns a step's strategy from the shared policy; off
// (the default) keeps the strict strategy and an explicit chain is validated.
func ResolveStepFailover(policy governance.SchedulingConfig, role, provider string, providers []Provider, required []string, allowModelOverride bool) (FailoverStrategy, error) {
	if policy.FallbackMode != governance.SchedulingFallbackExplicit {
		return StrictFailoverStrategy{}, nil
	}
	chain := policy.FallbackChains[role]
	if len(chain) == 0 {
		chain = policy.FallbackChains[provider]
	}
	if len(chain) == 0 {
		return StrictFailoverStrategy{}, nil
	}
	candidates, err := parseFallbackCandidates(chain)
	if err != nil {
		return nil, fmt.Errorf("fallback chain for %q: %w", role, err)
	}
	byName := make(map[string]Provider, len(providers))
	for _, p := range providers {
		if p != nil {
			byName[p.Name()] = p
		}
	}
	for _, candidate := range candidates {
		next, ok := byName[candidate.Provider]
		if !ok {
			return nil, fmt.Errorf("fallback chain for %q: candidate %q is not a provider this server runs", role, candidate.Provider)
		}
		if candidate.Model != "" && !allowModelOverride {
			return nil, fmt.Errorf("fallback chain for %q: candidate %q declares model %q but allow_model_override is false", role, candidate.Provider, candidate.Model)
		}
		// Permissions, MCP servers, tools, project restrictions, budget and
		// governance stay attached to the same role profile and gates; the
		// candidate only has to support what the request requires.
		if err := ValidateRequiredCapabilities(next, required); err != nil {
			return nil, fmt.Errorf("fallback chain for %q: candidate %q: %w", role, candidate.Provider, err)
		}
	}
	return NewExplicitFailoverStrategy(candidates, allowModelOverride), nil
}

// parseFallbackCandidates reads "provider" or "provider/model" entries.
func parseFallbackCandidates(entries []string) ([]FallbackCandidate, error) {
	out := make([]FallbackCandidate, 0, len(entries))
	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		provider, model, err := governance.ParseFallbackTarget(entry)
		if err != nil {
			return nil, err
		}
		if _, duplicate := seen[provider]; duplicate {
			continue
		}
		seen[provider] = struct{}{}
		out = append(out, FallbackCandidate{Provider: provider, Model: model})
	}
	return out, nil
}

// FailoverReporter reports sanitized "from -> to (cause)" switches.
type FailoverReporter interface {
	Decisions() []string
}

// ExplicitFailoverStrategy rotates through a declared, pre-validated chain on
// a typed rate-limit signal; it never inspects error text or substitutes an
// undeclared provider. It is stateful: one instance per step.
type ExplicitFailoverStrategy struct {
	candidates         []FallbackCandidate
	allowModelOverride bool
	tried              map[string]struct{}
	decisions          []string
}

// NewExplicitFailoverStrategy returns a strategy over a validated chain.
func NewExplicitFailoverStrategy(candidates []FallbackCandidate, allowModelOverride bool) *ExplicitFailoverStrategy {
	return &ExplicitFailoverStrategy{candidates: candidates, allowModelOverride: allowModelOverride, tried: map[string]struct{}{}}
}

func (s *ExplicitFailoverStrategy) Reset() { s.tried = map[string]struct{}{}; s.decisions = nil }

func (s *ExplicitFailoverStrategy) Decisions() []string { return append([]string(nil), s.decisions...) }

func (s *ExplicitFailoverStrategy) IsQuotaExhausted(err error, _ ProviderResponse) bool {
	if _, ok := RateLimitOf(err); ok {
		return true
	}
	var failure *ProviderFailure
	return errors.As(err, &failure) && failure.Code == ProviderRateLimited
}

// NextCandidate returns the next untried candidate, keeping the current model
// unless the candidate declares one and overrides are allowed.
func (s *ExplicitFailoverStrategy) NextCandidate(_ context.Context, _ string, current orchestration.ProviderRef, _ []orchestration.ProviderRef, err error) (orchestration.ProviderRef, bool) {
	currentProvider := current.Provider
	if currentProvider == "" {
		currentProvider = current.Name
	}
	s.tried[currentProvider] = struct{}{}
	cause := ProviderRateLimited
	var failure *ProviderFailure
	if _, typed := RateLimitOf(err); !typed && errors.As(err, &failure) && failure.Code != "" {
		cause = failure.Code
	}
	for _, candidate := range s.candidates {
		if _, already := s.tried[candidate.Provider]; already {
			continue
		}
		model := current.Model
		if candidate.Model != "" {
			if !s.allowModelOverride {
				continue
			}
			model = candidate.Model
		}
		s.decisions = append(s.decisions, currentProvider+" -> "+candidate.Provider+" ("+cause+")")
		return orchestration.ProviderRef{Name: candidate.Provider, Provider: candidate.Provider, Model: model}, true
	}
	return orchestration.ProviderRef{}, false
}
