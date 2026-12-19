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

// ExecutionBudgetExceededResultCode is the durable result code of an
// execution stopped by its budget, as the worker records it (ADR 0046 D5).
const ExecutionBudgetExceededResultCode = "execution_budget_exceeded"

// ErrExecutionBudgetExceeded is the typed exhaustion of an execution budget;
// every route closes the lineage escalated, never done (ADR 0046 D5).
type ErrExecutionBudgetExceeded struct {
	// Limit is the exhausted dimension: "tokens", "cost" or "turns".
	Limit string
	Used  ExecutionUsage
	Max   ExecutionBudget
}

func (e *ErrExecutionBudgetExceeded) Error() string {
	msg := fmt.Sprintf("execution budget exceeded: %s (tokens=%d max=%d, cost=$%.6f max=$%.6f, turns=%d max=%d)",
		e.Limit, e.Used.Tokens, e.Max.MaxTokens, e.Used.CostUSD, e.Max.MaxCostUSD, e.Used.Turns, e.Max.MaxTurns)
	if e.Used.Unverified > 0 {
		msg += fmt.Sprintf(" [unverified: %d sealed steps carry no own estimate]", e.Used.Unverified)
	}
	return msg
}

// Remaining returns the budget left per limit, clamped at zero. Zero means
// "disabled", so a caller that inherits a remainder must check Exhausted
// first (ADR 0046 D1).
func (b ExecutionBudget) Remaining(usage ExecutionUsage) ExecutionBudget {
	return ExecutionBudget{
		MaxTokens:  remainingInt(b.MaxTokens, usage.Tokens),
		MaxCostUSD: remainingCost(b.MaxCostUSD, usage.CostUSD),
		MaxTurns:   remainingInt(b.MaxTurns, usage.Turns),
	}
}

// Exhausted reports whether an enabled limit has no capacity left. Unlike
// Remaining it keeps the exhausted limit distinct from a disabled one.
func (b ExecutionBudget) Exhausted(usage ExecutionUsage) bool {
	return (b.MaxTokens > 0 && usage.Tokens >= b.MaxTokens) ||
		(b.MaxCostUSD > 0 && usage.CostUSD >= b.MaxCostUSD) ||
		(b.MaxTurns > 0 && usage.Turns >= b.MaxTurns)
}

func remainingInt(limit, used int) int {
	if limit <= 0 || used >= limit {
		return 0
	}
	return limit - used
}

func remainingCost(limit, used float64) float64 {
	if limit <= 0 || used >= limit {
		return 0
	}
	return limit - used
}

// ExecutionReport is the additive view of one execution: budget, consumption
// and remainder. Unverified steps make the remainder an upper bound and cost
// stays unknown until measured; neither is ever a claimed zero (ADR 0046 D7).
type ExecutionReport struct {
	Budget    ExecutionBudget `json:"budget"`
	Used      ExecutionUsage  `json:"used"`
	Remaining ExecutionBudget `json:"remaining"`
}

// NewExecutionReport pairs a declared budget with the usage of its ledger.
func NewExecutionReport(budget ExecutionBudget, usage ExecutionUsage) ExecutionReport {
	return ExecutionReport{Budget: budget, Used: usage, Remaining: budget.Remaining(usage)}
}

// Text renders the three views in one line, keeping unknown values unknown.
func (r ExecutionReport) Text() string {
	cost := "unknown"
	if r.Used.CostMeasured > 0 {
		cost = fmt.Sprintf("$%.6f", r.Used.CostUSD)
	}
	return fmt.Sprintf("budget[tokens=%d cost=$%.6f turns=%d] used[tokens=%d cost=%s turns=%d unverified=%d] remaining[tokens=%d cost=$%.6f turns=%d]",
		r.Budget.MaxTokens, r.Budget.MaxCostUSD, r.Budget.MaxTurns,
		r.Used.Tokens, cost, r.Used.Turns, r.Used.Unverified,
		r.Remaining.MaxTokens, r.Remaining.MaxCostUSD, r.Remaining.MaxTurns)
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
