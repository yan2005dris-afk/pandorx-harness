package compact_context

import (
	"fmt"
	"strings"

	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
)

// CompactionTriggered is the event kind emitted when context compaction runs.
const CompactionTriggered = "CompactionTriggered"

// CompactionEvent is the traceable record emitted into the session/lineage
// event bus when compaction triggers (S4).
type CompactionEvent struct {
	Kind      string `json:"kind"`
	SessionID string `json:"session_id,omitempty"`
	Total     int    `json:"total_tokens"`
	Threshold int    `json:"threshold_tokens"`
	Manual    bool   `json:"manual"`
}

// CompactionResult is the outcome of a compaction attempt.
type CompactionResult struct {
	Triggered   bool               `json:"triggered"`
	Manual      bool               `json:"manual"`
	TotalTokens int                `json:"total_tokens"`
	Threshold   int                `json:"threshold_tokens"`
	Compacted   []chat.ChatMessage `json:"compacted"`
	Summary     string             `json:"summary"`
	Event       CompactionEvent    `json:"event"`
}

// IsCompactCommand reports whether content is the manual /compact command.
func IsCompactCommand(content string) bool {
	return strings.TrimSpace(content) == "/compact"
}

// EstimateTokens returns the estimated active token usage for messages.
// Provider counts (TokensIn+TokensOut) win when present; otherwise content
// is estimated at ~4 chars per token.
func EstimateTokens(messages []chat.ChatMessage) int {
	total := 0
	for _, m := range messages {
		if m.TokensIn+m.TokensOut > 0 {
			total += m.TokensIn + m.TokensOut
			continue
		}
		total += (len(m.Content) + 3) / 4
	}
	return total
}

// CompactionThreshold returns the token count at which compaction triggers.
func CompactionThreshold(maxContextTokens int, ratio float64) int {
	if maxContextTokens <= 0 {
		maxContextTokens = 128000
	}
	if ratio <= 0 || ratio > 1 {
		ratio = 0.70
	}
	return int(float64(maxContextTokens) * ratio)
}

// ShouldCompact reports whether total tokens cross the effective threshold.
func ShouldCompact(totalTokens, maxContextTokens int, ratio float64) bool {
	return totalTokens >= CompactionThreshold(maxContextTokens, ratio)
}

// TokenBudget is the S2 budget tracker for one session.
type TokenBudget struct {
	Total     int `json:"total_tokens"`
	Threshold int `json:"threshold_tokens"`
	Max       int `json:"max_context_tokens"`
}

// BudgetFor evaluates a session's token budget against its model window.
func BudgetFor(messages []chat.ChatMessage, maxContextTokens int, ratio float64) TokenBudget {
	if maxContextTokens <= 0 {
		maxContextTokens = 128000
	}
	return TokenBudget{
		Total:     EstimateTokens(messages),
		Threshold: CompactionThreshold(maxContextTokens, ratio),
		Max:       maxContextTokens,
	}
}

// ShouldCompact reports whether the budget crossed its threshold.
func (b TokenBudget) ShouldCompact() bool {
	return b.Total >= b.Threshold
}

// IsAnchor reports whether a message must be preserved verbatim during
// compaction: system rules, user instructions/invariants, PDD task specs,
// active plans, and the latest user message are anchors.
func IsAnchor(m chat.ChatMessage, latestUserID string) bool {
	if m.Role == chat.ChatRoleSystem {
		return true
	}
	if latestUserID != "" && m.ID == latestUserID {
		return true
	}
	if m.Role != chat.ChatRoleUser {
		return false
	}
	c := m.Content
	lower := strings.ToLower(c)
	switch {
	case strings.Contains(c, "pdd/tasks/"),
		strings.Contains(c, "pdd/active/"),
		strings.Contains(c, "plan.md"),
		strings.Contains(c, "## Specs"),
		strings.Contains(lower, "user instruction"),
		strings.Contains(lower, "architectural constraint"),
		strings.Contains(lower, "never "),
		strings.Contains(lower, "do not touch"),
		strings.Contains(lower, "must not"),
		strings.Contains(lower, "no tocar"):
		return true
	}
	return false
}

// LatestUserID returns the ID of the most recent user message, if any.
func LatestUserID(messages []chat.ChatMessage) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == chat.ChatRoleUser {
			return messages[i].ID
		}
	}
	return ""
}

// CompactService wraps a CompactionStrategy so callers can swap strategies
// at runtime while keeping the public API stable.
type CompactService struct {
	Strategy CompactionStrategy
}

// NewCompactService returns a service backed by the given strategy.
// If strategy is nil it defaults to AnchorPreservingStrategy.
func NewCompactService(strategy CompactionStrategy) *CompactService {
	if strategy == nil {
		strategy = &AnchorPreservingStrategy{}
	}
	return &CompactService{Strategy: strategy}
}

// Compact delegates to the configured strategy.
func (svc *CompactService) Compact(messages []chat.ChatMessage, maxContextTokens int, ratio float64) CompactionResult {
	return svc.Strategy.Compact(messages, maxContextTokens, ratio)
}

// ManualCompact forces compaction regardless of the threshold.
func (svc *CompactService) ManualCompact(messages []chat.ChatMessage, maxContextTokens int, ratio float64) CompactionResult {
	budget := BudgetFor(messages, maxContextTokens, ratio)
	return compact(messages, budget, true)
}

// ShouldCompact delegates to the configured strategy.
func (svc *CompactService) ShouldCompact(messages []chat.ChatMessage, maxContextTokens int, ratio float64) bool {
	return svc.Strategy.ShouldCompact(messages, maxContextTokens, ratio)
}

func compact(messages []chat.ChatMessage, budget TokenBudget, manual bool) CompactionResult {
	latestID := LatestUserID(messages)
	anchors := []chat.ChatMessage{}
	intermediate := []chat.ChatMessage{}
	for _, m := range messages {
		if IsAnchor(m, latestID) {
			anchors = append(anchors, m)
		} else {
			intermediate = append(intermediate, m)
		}
	}
	summary := summarize(intermediate, budget)
	summaryMsg := chat.ChatMessage{
		ID:        "cm_compaction_summary",
		SessionID: sessionIDOf(messages),
		Role:      chat.ChatRoleSystem,
		Content:   summary,
	}
	out := make([]chat.ChatMessage, 0, len(anchors)+1)
	// Keep original anchor order; insert summary before the trailing
	// latest-user anchor when present so context reads chronologically.
	inserted := false
	for _, a := range anchors {
		if !inserted && len(intermediate) > 0 && a.ID == latestID {
			out = append(out, summaryMsg)
			inserted = true
		}
		out = append(out, a)
	}
	if !inserted && len(intermediate) > 0 {
		out = append(out, summaryMsg)
	}
	if len(intermediate) == 0 && anchors != nil {
		// Nothing to summarize: return anchors unchanged but still report
		// the trigger so callers can emit the event exactly once.
		out = append([]chat.ChatMessage(nil), anchors...)
	}
	return CompactionResult{
		Triggered:   true,
		Manual:      manual,
		TotalTokens: budget.Total,
		Threshold:   budget.Threshold,
		Compacted:   out,
		Summary:     summary,
		Event: CompactionEvent{
			Kind:      CompactionTriggered,
			SessionID: sessionIDOf(messages),
			Total:     budget.Total,
			Threshold: budget.Threshold,
			Manual:    manual,
		},
	}
}

func summarize(intermediate []chat.ChatMessage, budget TokenBudget) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Compacted %d message(s) into summary (tokens=%d threshold=%d).", len(intermediate), budget.Total, budget.Threshold)
	for _, m := range intermediate {
		line := strings.Join(strings.Fields(m.Content), " ")
		if len(line) > 80 {
			line = line[:80] + "…"
		}
		fmt.Fprintf(&b, "\n- %s: %s", m.Role, line)
	}
	return b.String()
}

func sessionIDOf(messages []chat.ChatMessage) string {
	if len(messages) > 0 {
		return messages[0].SessionID
	}
	return ""
}
