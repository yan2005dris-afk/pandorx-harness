package compact_context

import chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"

// CompactionStrategy defines the polymorphic interface for context
// compaction.  Each strategy decides independently whether compaction
// is needed and how to reduce the message history while preserving
// critical anchors (system rules, PDD specs, user instructions).
type CompactionStrategy interface {
	// Name returns the human-readable strategy identifier.
	Name() string

	// ShouldCompact reports whether the message history should be
	// compacted given the token budget parameters.
	ShouldCompact(messages []chat.ChatMessage, maxTokens int, ratio float64) bool

	// Compact reduces the message history according to the strategy
	// rules.  On any internal error it must return the original
	// messages unchanged (fallback safety).
	Compact(messages []chat.ChatMessage, maxTokens int, ratio float64) CompactionResult
}

// --- AnchorPreservingStrategy ------------------------------------------------

// AnchorPreservingStrategy preserves architectural invariants, PDD specs,
// system directives and the latest user message verbatim, while distilling
// intermediate turns into a summary.
type AnchorPreservingStrategy struct{}

func (s *AnchorPreservingStrategy) Name() string { return "anchor-preserving" }

func (s *AnchorPreservingStrategy) ShouldCompact(messages []chat.ChatMessage, maxTokens int, ratio float64) bool {
	return ShouldCompact(EstimateTokens(messages), maxTokens, ratio)
}

func (s *AnchorPreservingStrategy) Compact(messages []chat.ChatMessage, maxTokens int, ratio float64) CompactionResult {
	budget := BudgetFor(messages, maxTokens, ratio)
	if !budget.ShouldCompact() {
		return CompactionResult{
			Triggered:   false,
			TotalTokens: budget.Total,
			Threshold:   budget.Threshold,
			Compacted:   copyMessages(messages),
			Event:       CompactionEvent{Kind: "", SessionID: sessionIDOf(messages), Total: budget.Total, Threshold: budget.Threshold},
		}
	}
	return compact(messages, budget, false)
}

// --- SlidingWindowStrategy ---------------------------------------------------

// SlidingWindowStrategy preserves system anchors (all system messages)
// and keeps a sliding window of the last K user/assistant turns,
// discarding intermediate messages that fall outside the window.
type SlidingWindowStrategy struct {
	// WindowSize is the number of recent user/assistant turns to keep.
	// Zero or negative values default to 10.
	WindowSize int
}

func (s *SlidingWindowStrategy) Name() string { return "sliding-window" }

func (s *SlidingWindowStrategy) ShouldCompact(messages []chat.ChatMessage, maxTokens int, ratio float64) bool {
	return ShouldCompact(EstimateTokens(messages), maxTokens, ratio)
}

func (s *SlidingWindowStrategy) Compact(messages []chat.ChatMessage, maxTokens int, ratio float64) CompactionResult {
	budget := BudgetFor(messages, maxTokens, ratio)
	if !budget.ShouldCompact() {
		return CompactionResult{
			Triggered:   false,
			TotalTokens: budget.Total,
			Threshold:   budget.Threshold,
			Compacted:   copyMessages(messages),
			Event:       CompactionEvent{Kind: "", SessionID: sessionIDOf(messages), Total: budget.Total, Threshold: budget.Threshold},
		}
	}

	window := s.WindowSize
	if window <= 0 {
		window = 10
	}

	latestID := LatestUserID(messages)

	// Separate system anchors from conversational turns.
	var anchors []chat.ChatMessage
	var turns []chat.ChatMessage
	for _, m := range messages {
		if m.Role == chat.ChatRoleSystem {
			anchors = append(anchors, m)
		} else {
			turns = append(turns, m)
		}
	}

	// Keep the last `window` turns; summarize the rest.
	var kept []chat.ChatMessage
	var dropped []chat.ChatMessage
	if len(turns) > window {
		dropped = turns[:len(turns)-window]
		kept = turns[len(turns)-window:]
	} else {
		kept = turns
	}

	// Always keep the latest user message as an anchor even if it
	// would otherwise be in the dropped set.
	if latestID != "" {
		found := false
		for _, m := range kept {
			if m.ID == latestID {
				found = true
				break
			}
		}
		if !found {
			for i, m := range dropped {
				if m.ID == latestID {
					dropped = append(dropped[:i], dropped[i+1:]...)
					kept = append(kept, m)
					break
				}
			}
		}
	}

	summary := summarize(dropped, budget)
	summaryMsg := chat.ChatMessage{
		ID:        "cm_compaction_summary",
		SessionID: sessionIDOf(messages),
		Role:      chat.ChatRoleSystem,
		Content:   summary,
	}

	out := make([]chat.ChatMessage, 0, len(anchors)+len(kept)+1)
	out = append(out, anchors...)
	if len(dropped) > 0 {
		out = append(out, summaryMsg)
	}
	out = append(out, kept...)

	return CompactionResult{
		Triggered:   true,
		TotalTokens: budget.Total,
		Threshold:   budget.Threshold,
		Compacted:   out,
		Summary:     summary,
		Event: CompactionEvent{
			Kind:      CompactionTriggered,
			SessionID: sessionIDOf(messages),
			Total:     budget.Total,
			Threshold: budget.Threshold,
		},
	}
}

// --- NoOpStrategy ------------------------------------------------------------

// NoOpStrategy returns messages uncompacted.  Useful for testing and
// debugging where full fidelity is required.
type NoOpStrategy struct{}

func (s *NoOpStrategy) Name() string { return "noop" }

func (s *NoOpStrategy) ShouldCompact(messages []chat.ChatMessage, maxTokens int, ratio float64) bool {
	return false
}

func (s *NoOpStrategy) Compact(messages []chat.ChatMessage, maxTokens int, ratio float64) CompactionResult {
	budget := BudgetFor(messages, maxTokens, ratio)
	return CompactionResult{
		Triggered:   false,
		TotalTokens: budget.Total,
		Threshold:   budget.Threshold,
		Compacted:   copyMessages(messages),
		Event:       CompactionEvent{Kind: "", SessionID: sessionIDOf(messages), Total: budget.Total, Threshold: budget.Threshold},
	}
}

// copyMessages returns a shallow copy of messages that is never nil.
func copyMessages(messages []chat.ChatMessage) []chat.ChatMessage {
	if messages == nil {
		return []chat.ChatMessage{}
	}
	out := make([]chat.ChatMessage, len(messages))
	copy(out, messages)
	return out
}
