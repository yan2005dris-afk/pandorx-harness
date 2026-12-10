package domain

import (
	"fmt"
)

// SchemaContextMgmt is the JSON schema identifier for context management artifacts.
const SchemaContextMgmt = "pandorx.context_mgmt/v1"

// DefaultCompactionThreshold is the default ratio (70%) at which compaction triggers.
const DefaultCompactionThreshold = 0.70

// ContextWindow defines the token boundaries for a single agent interaction.
type ContextWindow struct {
	// MaxTokens is the maximum token capacity of the model's context window.
	MaxTokens int

	// CurrentTokens is the estimated tokens consumed so far.
	CurrentTokens int

	// Threshold is the ratio (0.0–1.0) of MaxTokens at which compaction triggers.
	// Default: 0.70 (70%).
	Threshold float64
}

// ThresholdTokens returns the absolute token count at which compaction should
// trigger based on the configured threshold ratio.
func (cw ContextWindow) ThresholdTokens() int {
	ratio := cw.Threshold
	if ratio <= 0 || ratio > 1 {
		ratio = DefaultCompactionThreshold
	}
	return int(float64(cw.MaxTokens) * ratio)
}

// IsCompactionNeeded reports whether CurrentTokens has crossed the threshold.
func (cw ContextWindow) IsCompactionNeeded() bool {
	return cw.CurrentTokens >= cw.ThresholdTokens()
}

// RemainingTokens returns how many tokens are left before hitting MaxTokens.
func (cw ContextWindow) RemainingTokens() int {
	remaining := cw.MaxTokens - cw.CurrentTokens
	if remaining < 0 {
		return 0
	}
	return remaining
}

// Utilization returns the fraction of the window currently used (0.0–1.0+).
func (cw ContextWindow) Utilization() float64 {
	if cw.MaxTokens <= 0 {
		return 0
	}
	return float64(cw.CurrentTokens) / float64(cw.MaxTokens)
}

// Validate checks ContextWindow invariants.
func (cw *ContextWindow) Validate() error {
	if cw == nil {
		return fmt.Errorf("context_mgmt: ContextWindow is nil")
	}
	if cw.MaxTokens <= 0 {
		return fmt.Errorf("context_mgmt: ContextWindow.MaxTokens must be > 0, got %d", cw.MaxTokens)
	}
	if cw.CurrentTokens < 0 {
		return fmt.Errorf("context_mgmt: ContextWindow.CurrentTokens must be >= 0, got %d", cw.CurrentTokens)
	}
	if cw.Threshold < 0 || cw.Threshold > 1 {
		return fmt.Errorf("context_mgmt: ContextWindow.Threshold must be in [0,1], got %f", cw.Threshold)
	}
	return nil
}

// Budget tracks token allocation for a specific role or session.
type Budget struct {
	// AllocatedTokens is the total tokens reserved for this budget.
	AllocatedTokens int

	// UsedTokens is the tokens consumed so far.
	UsedTokens int

	// ReserveTokens is the minimum tokens to keep available (e.g., for system prompts).
	ReserveTokens int
}

// AvailableTokens returns tokens available for new content, respecting the reserve.
func (b Budget) AvailableTokens() int {
	avail := b.AllocatedTokens - b.UsedTokens - b.ReserveTokens
	if avail < 0 {
		return 0
	}
	return avail
}

// IsExhausted reports whether the budget has no available tokens left.
func (b Budget) IsExhausted() bool {
	return b.AvailableTokens() == 0
}

// CanAllocate reports whether requesting tokens would fit within the budget.
func (b Budget) CanAllocate(requested int) bool {
	return requested <= b.AvailableTokens()
}

// Allocate deducts tokens from the budget. It returns an error if the request
// exceeds available tokens.
func (b *Budget) Allocate(requested int) error {
	if b == nil {
		return fmt.Errorf("context_mgmt: Budget is nil")
	}
	if requested < 0 {
		return fmt.Errorf("context_mgmt: requested tokens must be >= 0, got %d", requested)
	}
	if !b.CanAllocate(requested) {
		return fmt.Errorf("context_mgmt: cannot allocate %d tokens, only %d available", requested, b.AvailableTokens())
	}
	b.UsedTokens += requested
	return nil
}

// Validate checks Budget invariants.
func (b *Budget) Validate() error {
	if b == nil {
		return fmt.Errorf("context_mgmt: Budget is nil")
	}
	if b.AllocatedTokens < 0 {
		return fmt.Errorf("context_mgmt: Budget.AllocatedTokens must be >= 0, got %d", b.AllocatedTokens)
	}
	if b.UsedTokens < 0 {
		return fmt.Errorf("context_mgmt: Budget.UsedTokens must be >= 0, got %d", b.UsedTokens)
	}
	if b.ReserveTokens < 0 {
		return fmt.Errorf("context_mgmt: Budget.ReserveTokens must be >= 0, got %d", b.ReserveTokens)
	}
	if b.UsedTokens > b.AllocatedTokens {
		return fmt.Errorf("context_mgmt: Budget.UsedTokens (%d) exceeds AllocatedTokens (%d)", b.UsedTokens, b.AllocatedTokens)
	}
	return nil
}

// TokenCounter is the interface for estimating token counts from raw text.
type TokenCounter interface {
	// CountTokens returns the estimated number of tokens in the given text.
	CountTokens(text string) int
}
