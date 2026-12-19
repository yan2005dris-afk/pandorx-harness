package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// ExecutionBudget declares the caps of one execution: tokens, cost in USD and
// turns (completed steps). It belongs to the execution (Job/ExecutionRun), not
// to an attempt: a retry consumes the same budget instead of receiving a new
// one (ADR 0046 D1). Zero disables each limit independently and a negative
// value is invalid.
type ExecutionBudget struct {
	MaxTokens  int     `json:"max_tokens,omitempty" yaml:"max_tokens,omitempty"`
	MaxCostUSD float64 `json:"max_cost_usd,omitempty" yaml:"max_cost_usd,omitempty"`
	MaxTurns   int     `json:"max_turns,omitempty" yaml:"max_turns,omitempty"`
}

// ExecutionBudgetFingerprintVersion identifies the canonical budget encoding.
// Any change to the fields or their meaning must bump it.
const ExecutionBudgetFingerprintVersion = "pandorx.execution.budget/v1"

// Validate rejects negative limits. Zero is valid and means disabled.
func (b ExecutionBudget) Validate() error {
	if b.MaxTokens < 0 {
		return fmt.Errorf("execution budget: max tokens must be non-negative, got %d", b.MaxTokens)
	}
	if b.MaxCostUSD < 0 {
		return fmt.Errorf("execution budget: max cost usd must be non-negative, got %v", b.MaxCostUSD)
	}
	if b.MaxTurns < 0 {
		return fmt.Errorf("execution budget: max turns must be non-negative, got %d", b.MaxTurns)
	}
	return nil
}

// IsZero reports whether every limit is disabled.
func (b ExecutionBudget) IsZero() bool {
	return b == ExecutionBudget{}
}

// MostRestrictive takes the tightest declared limit per field. Zero means "no
// cap", so it never loosens a limit the other declaration imposes: a child can
// only inherit a budget equal to or tighter than its parent's (ADR 0046 D1).
func (b ExecutionBudget) MostRestrictive(other ExecutionBudget) ExecutionBudget {
	return ExecutionBudget{
		MaxTokens:  tightestInt(b.MaxTokens, other.MaxTokens),
		MaxCostUSD: tightestCost(b.MaxCostUSD, other.MaxCostUSD),
		MaxTurns:   tightestInt(b.MaxTurns, other.MaxTurns),
	}
}

func tightestInt(a, b int) int {
	switch {
	case a <= 0:
		return b
	case b <= 0:
		return a
	case a < b:
		return a
	default:
		return b
	}
}

func tightestCost(a, b float64) float64 {
	switch {
	case a <= 0:
		return b
	case b <= 0:
		return a
	case a < b:
		return a
	default:
		return b
	}
}

// Fingerprint returns the versioned SHA-256 of the canonical budget encoding.
// Two budgets are equivalent exactly when their fingerprints match, so it is
// what the request and frozen-config fingerprints embed.
func (b ExecutionBudget) Fingerprint() string {
	payload, err := json.Marshal([]any{
		ExecutionBudgetFingerprintVersion, b.MaxTokens, b.MaxCostUSD, b.MaxTurns,
	})
	if err != nil {
		// The fields are JSON-native scalars: encoding cannot fail.
		panic(fmt.Sprintf("execution budget: encode fingerprint: %v", err))
	}
	sum := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(sum[:])
}
