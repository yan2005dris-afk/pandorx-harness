package run_flow

import (
	"context"
	"errors"
	"strings"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// Candidate describes a single provider candidate for failover rotation.
// It mirrors the minimal information needed to switch providers mid-step.
type Candidate struct {
	Provider string
	Model    string
}

// ErrAllProvidersExhausted is returned when every candidate provider for a
// role step has been tried and all returned quota-exhaustion errors.
var ErrAllProvidersExhausted = errors.New("run_flow: all providers exhausted (quota/rate-limit)")

// FailoverStrategy determines how the Service reacts when a provider call
// fails with a quota-exhaustion or rate-limiting error.
//
// The interface is consumed by run_flow.Service.invokeProviderWithFailover
// to decide whether to retry with an alternative provider or propagate the
// error immediately.
type FailoverStrategy interface {
	// IsQuotaExhausted reports whether the error represents rate-limiting,
	// HTTP 429, or quota exhaustion.
	IsQuotaExhausted(err error, resp ProviderResponse) bool

	// NextCandidate returns the fallback candidate for the role when the
	// current provider fails. The returned bool is false when no further
	// candidate is available (all have been tried or the list is empty).
	//
	// The implementation must track which providers have already been tried
	// to avoid infinite cycles.
	NextCandidate(ctx context.Context, role string, current orchestration.ProviderRef, candidates []orchestration.ProviderRef, err error) (orchestration.ProviderRef, bool)
}

// StrictFailoverStrategy is the legacy behavior: never retries, always
// propagates the error. It satisfies FailoverStrategy so existing callers
// that do not configure a strategy get the same behavior as before.
type StrictFailoverStrategy struct{}

// IsQuotaExhausted always returns false — the strict strategy never
// considers an error recoverable.
func (StrictFailoverStrategy) IsQuotaExhausted(err error, resp ProviderResponse) bool {
	return false
}

// NextCandidate always returns false — the strict strategy never falls
// back to another provider.
func (StrictFailoverStrategy) NextCandidate(_ context.Context, _ string, _ orchestration.ProviderRef, _ []orchestration.ProviderRef, _ error) (orchestration.ProviderRef, bool) {
	return orchestration.ProviderRef{}, false
}

// CascadeFailoverStrategy evaluates alternative candidates and rotates
// orderly through the provider list when the current provider fails with
// a quota-exhaustion error.
//
// It tracks tried providers internally to avoid cycles. Create a new
// instance per step invocation via NewCascadeFailoverStrategy().
type CascadeFailoverStrategy struct {
	// tried tracks the set of provider names already attempted for the
	// current step. It is populated on each NextCandidate call.
	tried map[string]struct{}
}

// NewCascadeFailoverStrategy returns a fresh CascadeFailoverStrategy ready
// to track tried providers for one step invocation.
func NewCascadeFailoverStrategy() *CascadeFailoverStrategy {
	return &CascadeFailoverStrategy{
		tried: make(map[string]struct{}),
	}
}

// quotaExhaustedPatterns lists substrings (case-insensitive) that indicate
// a quota-exhaustion or rate-limiting error across common provider CLIs.
var quotaExhaustedPatterns = []string{
	"429",
	"resource_exhausted",
	"free usage limit reached",
	"quota reached",
	"rate limit",
	"freeusagelimiterror",
	"free usage limit error",
	"quota exceeded",
	"billing not enabled",
	"api key not found",
	"insufficient quota",
}

// IsQuotaExhausted checks the error message and ProviderResponse.StopReason
// for known quota-exhaustion patterns.
func (s *CascadeFailoverStrategy) IsQuotaExhausted(err error, resp ProviderResponse) bool {
	if err != nil {
		msg := strings.ToLower(err.Error())
		for _, pat := range quotaExhaustedPatterns {
			if strings.Contains(msg, pat) {
				return true
			}
		}
	}
	if resp.StopReason != "" {
		stop := strings.ToLower(resp.StopReason)
		for _, pat := range quotaExhaustedPatterns {
			if strings.Contains(stop, pat) {
				return true
			}
		}
	}
	return false
}

// NextCandidate returns the next provider in the candidate list that has
// not yet been tried. It marks the current provider as tried before
// searching, so repeated calls advance through the list.
//
// The candidates slice is the full list of providers configured for the
// role (e.g., all providers referenced by steps with the same role). The
// function returns the first candidate whose Name differs from any already
// tried.
func (s *CascadeFailoverStrategy) NextCandidate(_ context.Context, _ string, current orchestration.ProviderRef, candidates []orchestration.ProviderRef, _ error) (orchestration.ProviderRef, bool) {
	// Mark the current provider as tried.
	s.tried[current.Name] = struct{}{}

	for i := range candidates {
		if _, already := s.tried[candidates[i].Name]; !already {
			return candidates[i], true
		}
	}
	return orchestration.ProviderRef{}, false
}
