package run_flow_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// --- IsQuotaExhausted tests ---

func TestCascadeFailoverStrategy_IsQuotaExhausted(t *testing.T) {
	strategy := run_flow.NewCascadeFailoverStrategy()

	t.Run("detects HTTP 429 in error message", func(t *testing.T) {
		err := errors.New("HTTP 429 Too Many Requests")
		if !strategy.IsQuotaExhausted(err, run_flow.ProviderResponse{}) {
			t.Fatal("expected true for 429 error")
		}
	})

	t.Run("detects RESOURCE_EXHAUSTED", func(t *testing.T) {
		err := errors.New("rpc error: code = ResourceExhausted desc = quota exceeded")
		if !strategy.IsQuotaExhausted(err, run_flow.ProviderResponse{}) {
			t.Fatal("expected true for RESOURCE_EXHAUSTED")
		}
	})

	t.Run("detects Free usage limit reached", func(t *testing.T) {
		err := errors.New("Free usage limit reached for this project")
		if !strategy.IsQuotaExhausted(err, run_flow.ProviderResponse{}) {
			t.Fatal("expected true for Free usage limit reached")
		}
	})

	t.Run("detects quota reached", func(t *testing.T) {
		err := errors.New("Your quota reached — no more requests allowed")
		if !strategy.IsQuotaExhausted(err, run_flow.ProviderResponse{}) {
			t.Fatal("expected true for quota reached")
		}
	})

	t.Run("detects rate limit", func(t *testing.T) {
		err := errors.New("Rate limit exceeded, try again later")
		if !strategy.IsQuotaExhausted(err, run_flow.ProviderResponse{}) {
			t.Fatal("expected true for rate limit")
		}
	})

	t.Run("detects FreeUsageLimitError", func(t *testing.T) {
		err := errors.New("FreeUsageLimitError: monthly limit exceeded")
		if !strategy.IsQuotaExhausted(err, run_flow.ProviderResponse{}) {
			t.Fatal("expected true for FreeUsageLimitError")
		}
	})

	t.Run("detects quota exceeded", func(t *testing.T) {
		err := errors.New("quota exceeded for API key")
		if !strategy.IsQuotaExhausted(err, run_flow.ProviderResponse{}) {
			t.Fatal("expected true for quota exceeded")
		}
	})

	t.Run("detects billing not enabled", func(t *testing.T) {
		err := errors.New("billing not enabled for this account")
		if !strategy.IsQuotaExhausted(err, run_flow.ProviderResponse{}) {
			t.Fatal("expected true for billing not enabled")
		}
	})

	t.Run("detects insufficient quota", func(t *testing.T) {
		err := errors.New("insufficient quota to complete request")
		if !strategy.IsQuotaExhausted(err, run_flow.ProviderResponse{}) {
			t.Fatal("expected true for insufficient quota")
		}
	})

	t.Run("detects quota pattern in StopReason", func(t *testing.T) {
		resp := run_flow.ProviderResponse{StopReason: "RESOURCE_EXHAUSTED"}
		if !strategy.IsQuotaExhausted(nil, resp) {
			t.Fatal("expected true for RESOURCE_EXHAUSTED in StopReason")
		}
	})

	t.Run("detects 429 in StopReason", func(t *testing.T) {
		resp := run_flow.ProviderResponse{StopReason: "HTTP 429 rate limited"}
		if !strategy.IsQuotaExhausted(nil, resp) {
			t.Fatal("expected true for 429 in StopReason")
		}
	})

	t.Run("case insensitive detection", func(t *testing.T) {
		err := errors.New("resource_exhausted: free usage limit reached")
		if !strategy.IsQuotaExhausted(err, run_flow.ProviderResponse{}) {
			t.Fatal("expected true for lowercase resource_exhausted")
		}
	})

	t.Run("returns false for non-quota error", func(t *testing.T) {
		err := errors.New("connection refused")
		if strategy.IsQuotaExhausted(err, run_flow.ProviderResponse{}) {
			t.Fatal("expected false for connection refused")
		}
	})

	t.Run("returns false for context cancelled", func(t *testing.T) {
		err := context.Canceled
		if strategy.IsQuotaExhausted(err, run_flow.ProviderResponse{}) {
			t.Fatal("expected false for context.Canceled")
		}
	})

	t.Run("returns false for nil error and empty response", func(t *testing.T) {
		if strategy.IsQuotaExhausted(nil, run_flow.ProviderResponse{}) {
			t.Fatal("expected false for nil error and empty response")
		}
	})

	t.Run("returns false for syntax error", func(t *testing.T) {
		err := errors.New("syntax error: unexpected token")
		if strategy.IsQuotaExhausted(err, run_flow.ProviderResponse{}) {
			t.Fatal("expected false for syntax error")
		}
	})

	t.Run("returns false for timeout error", func(t *testing.T) {
		err := context.DeadlineExceeded
		if strategy.IsQuotaExhausted(err, run_flow.ProviderResponse{}) {
			t.Fatal("expected false for context.DeadlineExceeded")
		}
	})
}

// --- NextCandidate tests ---

func TestCascadeFailoverStrategy_NextCandidate(t *testing.T) {
	candidates := []orchestration.ProviderRef{
		{Name: "claude", Provider: "claude", Model: "opus-4-20250514"},
		{Name: "junie", Provider: "junie", Model: "qwen3-27b"},
		{Name: "gemini", Provider: "gemini", Model: "gemini-2.5-pro"},
		{Name: "ollama", Provider: "ollama", Model: "llama3.1"},
	}
	ctx := context.Background()

	t.Run("returns next candidate in order", func(t *testing.T) {
		strategy := run_flow.NewCascadeFailoverStrategy()
		current := candidates[0] // claude
		next, ok := strategy.NextCandidate(ctx, "implementer", current, candidates, errors.New("429"))
		if !ok {
			t.Fatal("expected next candidate")
		}
		if next.Name != "junie" {
			t.Fatalf("expected junie, got %s", next.Name)
		}
	})

	t.Run("advances through all candidates", func(t *testing.T) {
		strategy := run_flow.NewCascadeFailoverStrategy()
		expected := []string{"junie", "gemini", "ollama"}
		for i, want := range expected {
			current := candidates[i]
			next, ok := strategy.NextCandidate(ctx, "implementer", current, candidates, errors.New("429"))
			if !ok {
				t.Fatalf("step %d: expected next candidate", i)
			}
			if next.Name != want {
				t.Fatalf("step %d: expected %s, got %s", i, want, next.Name)
			}
		}
	})

	t.Run("returns false when all candidates tried", func(t *testing.T) {
		strategy := run_flow.NewCascadeFailoverStrategy()
		// Mark all as tried
		for i := range candidates {
			_, _ = strategy.NextCandidate(ctx, "implementer", candidates[i], candidates, errors.New("429"))
		}
		// Last candidate tried — no more left
		_, ok := strategy.NextCandidate(ctx, "implementer", candidates[len(candidates)-1], candidates, errors.New("429"))
		if ok {
			t.Fatal("expected false when all candidates tried")
		}
	})

	t.Run("avoids cycles — does not return already tried provider", func(t *testing.T) {
		strategy := run_flow.NewCascadeFailoverStrategy()
		// Try claude -> junie
		_, _ = strategy.NextCandidate(ctx, "implementer", candidates[0], candidates, errors.New("429"))
		next, ok := strategy.NextCandidate(ctx, "implementer", candidates[1], candidates, errors.New("429"))
		if !ok {
			t.Fatal("expected next candidate")
		}
		if next.Name == "claude" {
			t.Fatal("should not cycle back to claude")
		}
		if next.Name == "junie" {
			t.Fatal("should not return the current provider")
		}
	})

	t.Run("empty candidates returns false", func(t *testing.T) {
		strategy := run_flow.NewCascadeFailoverStrategy()
		current := candidates[0]
		_, ok := strategy.NextCandidate(ctx, "implementer", current, nil, errors.New("429"))
		if ok {
			t.Fatal("expected false for empty candidates")
		}
	})

	t.Run("single candidate — no fallback", func(t *testing.T) {
		strategy := run_flow.NewCascadeFailoverStrategy()
		single := []orchestration.ProviderRef{candidates[0]}
		_, ok := strategy.NextCandidate(ctx, "implementer", candidates[0], single, errors.New("429"))
		if ok {
			t.Fatal("expected false with single candidate")
		}
	})
}

// --- StrictFailoverStrategy tests ---

func TestStrictFailoverStrategy(t *testing.T) {
	strategy := run_flow.StrictFailoverStrategy{}
	ctx := context.Background()

	t.Run("IsQuotaExhausted always returns false", func(t *testing.T) {
		err := errors.New("HTTP 429 Too Many Requests")
		if strategy.IsQuotaExhausted(err, run_flow.ProviderResponse{}) {
			t.Fatal("expected false for strict strategy")
		}
	})

	t.Run("IsQuotaExhausted returns false for StopReason", func(t *testing.T) {
		resp := run_flow.ProviderResponse{StopReason: "RESOURCE_EXHAUSTED"}
		if strategy.IsQuotaExhausted(nil, resp) {
			t.Fatal("expected false for strict strategy with StopReason")
		}
	})

	t.Run("NextCandidate always returns false", func(t *testing.T) {
		candidates := []orchestration.ProviderRef{
			{Name: "claude", Provider: "claude", Model: "opus-4-20250514"},
			{Name: "junie", Provider: "junie", Model: "qwen3-27b"},
		}
		current := candidates[0]
		_, ok := strategy.NextCandidate(ctx, "implementer", current, candidates, errors.New("429"))
		if ok {
			t.Fatal("expected false for strict strategy NextCandidate")
		}
	})
}

// --- ErrAllProvidersExhausted tests ---

func TestErrAllProvidersExhausted(t *testing.T) {
	t.Run("error message is descriptive", func(t *testing.T) {
		msg := run_flow.ErrAllProvidersExhausted.Error()
		if !strings.Contains(msg, "all providers exhausted") {
			t.Fatalf("expected message to contain 'all providers exhausted', got: %s", msg)
		}
	})

	t.Run("can be used with errors.Is", func(t *testing.T) {
		wrapped := fmt.Errorf("wrapped: %w", run_flow.ErrAllProvidersExhausted)
		if !errors.Is(wrapped, run_flow.ErrAllProvidersExhausted) {
			t.Fatal("expected errors.Is to match wrapped ErrAllProvidersExhausted")
		}
	})
}

// --- FailoverStrategy interface satisfaction ---

func TestFailoverStrategyInterface(t *testing.T) {
	t.Run("StrictFailoverStrategy implements FailoverStrategy", func(t *testing.T) {
		var _ run_flow.FailoverStrategy = run_flow.StrictFailoverStrategy{}
	})

	t.Run("CascadeFailoverStrategy implements FailoverStrategy", func(t *testing.T) {
		var _ run_flow.FailoverStrategy = run_flow.NewCascadeFailoverStrategy()
	})
}
