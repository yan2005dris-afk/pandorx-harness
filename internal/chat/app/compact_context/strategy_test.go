package compact_context_test

import (
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/chat/app/compact_context"
	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// --- Helpers ----------------------------------------------------------------

var strategyMsgCounter int

func smsg(role chat.ChatRole, content string, tokensIn, tokensOut int) chat.ChatMessage {
	strategyMsgCounter++
	return chat.ChatMessage{
		ID:        "sm_" + string(rune('a'+strategyMsgCounter%26)) + string(rune('0'+strategyMsgCounter%10)),
		SessionID: "ss1",
		Role:      role,
		Content:   content,
		TokensIn:  tokensIn,
		TokensOut: tokensOut,
		CreatedAt: time.Now().UTC(),
	}
}

func makeMessages(n int) []chat.ChatMessage {
	msgs := make([]chat.ChatMessage, 0, n)
	for i := 0; i < n; i++ {
		role := chat.ChatRoleUser
		if i%2 == 1 {
			role = chat.ChatRoleAssistant
		}
		msgs = append(msgs, smsg(role, "turn "+string(rune('0'+i)), 10000, 5000))
	}
	return msgs
}

// --- S1: CompactionStrategy interface ----------------------------------------

func TestStrategyInterface_AnchorPreserving(t *testing.T) {
	var s compact_context.CompactionStrategy = &compact_context.AnchorPreservingStrategy{}
	if s.Name() != "anchor-preserving" {
		t.Fatalf("Name = %q, want %q", s.Name(), "anchor-preserving")
	}
}

func TestStrategyInterface_SlidingWindow(t *testing.T) {
	var s compact_context.CompactionStrategy = &compact_context.SlidingWindowStrategy{WindowSize: 5}
	if s.Name() != "sliding-window" {
		t.Fatalf("Name = %q, want %q", s.Name(), "sliding-window")
	}
}

func TestStrategyInterface_NoOp(t *testing.T) {
	var s compact_context.CompactionStrategy = &compact_context.NoOpStrategy{}
	if s.Name() != "noop" {
		t.Fatalf("Name = %q, want %q", s.Name(), "noop")
	}
}

// --- S2: AnchorPreservingStrategy --------------------------------------------

func TestAnchorPreserving_NoCompactionBelowThreshold(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.AnchorPreservingStrategy{}
	messages := []chat.ChatMessage{
		smsg(chat.ChatRoleUser, "hello", 10, 5),
		smsg(chat.ChatRoleAssistant, "hi", 20, 10),
	}
	res := s.Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if res.Triggered {
		t.Fatal("Triggered = true below threshold, want false")
	}
	if len(res.Compacted) != len(messages) {
		t.Fatalf("Compacted len = %d, want %d", len(res.Compacted), len(messages))
	}
}

func TestAnchorPreserving_TriggeredAtThreshold(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.AnchorPreservingStrategy{}
	messages := []chat.ChatMessage{
		smsg(chat.ChatRoleUser, "first verbose "+strings.Repeat("x", 500), 50000, 20000),
		smsg(chat.ChatRoleAssistant, "intermediate "+strings.Repeat("y", 500), 20000, 9999),
		smsg(chat.ChatRoleUser, "latest prompt", 1, 0),
	}
	res := s.Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if !res.Triggered {
		t.Fatal("Triggered = false at 70%+, want true")
	}
}

func TestAnchorPreserving_PreservesSystemAnchors(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.AnchorPreservingStrategy{}
	systemMsg := smsg(chat.ChatRoleSystem, "You must follow these rules. never break them.", 100, 0)
	messages := []chat.ChatMessage{
		systemMsg,
		smsg(chat.ChatRoleUser, "first verbose "+strings.Repeat("x", 500), 50000, 20000),
		smsg(chat.ChatRoleAssistant, "intermediate "+strings.Repeat("y", 500), 20000, 9999),
		smsg(chat.ChatRoleUser, "latest prompt", 1, 0),
	}
	res := s.Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if !res.Triggered {
		t.Fatal("expected triggered")
	}
	// System anchor must be present verbatim.
	found := false
	for _, m := range res.Compacted {
		if m.ID == systemMsg.ID && m.Content == systemMsg.Content {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("system anchor not preserved verbatim")
	}
}

func TestAnchorPreserving_PreservesPDDSpecs(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.AnchorPreservingStrategy{}
	pddMsg := smsg(chat.ChatRoleUser, "Read pdd/active/my-feature.md for the spec", 100, 0)
	messages := []chat.ChatMessage{
		smsg(chat.ChatRoleSystem, "system rules", 100, 0),
		smsg(chat.ChatRoleUser, "first verbose "+strings.Repeat("x", 500), 50000, 20000),
		smsg(chat.ChatRoleAssistant, "intermediate "+strings.Repeat("y", 500), 20000, 9999),
		pddMsg,
	}
	res := s.Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if !res.Triggered {
		t.Fatal("expected triggered")
	}
	found := false
	for _, m := range res.Compacted {
		if m.ID == pddMsg.ID && m.Content == pddMsg.Content {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("PDD spec anchor not preserved verbatim")
	}
}

func TestAnchorPreserving_PreservesLatestUserMessage(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.AnchorPreservingStrategy{}
	latestMsg := smsg(chat.ChatRoleUser, "latest prompt", 1, 0)
	messages := []chat.ChatMessage{
		smsg(chat.ChatRoleSystem, "system rules", 100, 0),
		smsg(chat.ChatRoleUser, "first verbose "+strings.Repeat("x", 500), 50000, 20000),
		smsg(chat.ChatRoleAssistant, "intermediate "+strings.Repeat("y", 500), 20000, 9999),
		latestMsg,
	}
	res := s.Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if !res.Triggered {
		t.Fatal("expected triggered")
	}
	found := false
	for _, m := range res.Compacted {
		if m.ID == latestMsg.ID && m.Content == latestMsg.Content {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("latest user message not preserved verbatim")
	}
}

func TestAnchorPreserving_ShouldCompact(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.AnchorPreservingStrategy{}
	messages := []chat.ChatMessage{
		smsg(chat.ChatRoleUser, "first verbose "+strings.Repeat("x", 500), 50000, 20000),
		smsg(chat.ChatRoleAssistant, "intermediate "+strings.Repeat("y", 500), 20000, 9999),
		smsg(chat.ChatRoleUser, "latest prompt", 1, 0),
	}
	if !s.ShouldCompact(messages, 128000, governance.DefaultCompactionThresholdRatio) {
		t.Fatal("ShouldCompact = false at 70%+, want true")
	}
}

// --- S3: SlidingWindowStrategy -----------------------------------------------

func TestSlidingWindow_NoCompactionBelowThreshold(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.SlidingWindowStrategy{WindowSize: 3}
	messages := []chat.ChatMessage{
		smsg(chat.ChatRoleUser, "hello", 10, 5),
		smsg(chat.ChatRoleAssistant, "hi", 20, 10),
	}
	res := s.Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if res.Triggered {
		t.Fatal("Triggered = true below threshold, want false")
	}
	if len(res.Compacted) != len(messages) {
		t.Fatalf("Compacted len = %d, want %d", len(res.Compacted), len(messages))
	}
}

func TestSlidingWindow_PreservesSystemAnchors(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.SlidingWindowStrategy{WindowSize: 2}
	systemMsg := smsg(chat.ChatRoleSystem, "system rules", 100, 0)
	messages := makeMessages(12) // 12 turns = 60000 tokens each -> 360000 total
	messages = append([]chat.ChatMessage{systemMsg}, messages...)
	res := s.Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if !res.Triggered {
		t.Fatal("expected triggered")
	}
	found := false
	for _, m := range res.Compacted {
		if m.ID == systemMsg.ID && m.Content == systemMsg.Content {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("system anchor not preserved in sliding window")
	}
}

func TestSlidingWindow_KeepsLastKTurns(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.SlidingWindowStrategy{WindowSize: 4}
	messages := makeMessages(12)
	res := s.Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if !res.Triggered {
		t.Fatal("expected triggered")
	}
	// Count non-system messages in result (excluding summary).
	count := 0
	for _, m := range res.Compacted {
		if m.Role != chat.ChatRoleSystem || (m.Role == chat.ChatRoleSystem && m.ID != "cm_compaction_summary") {
			count++
		}
	}
	// Should have 4 kept turns + summary message (system role)
	if count != 4 {
		t.Fatalf("non-system messages = %d, want 4 (window size)", count)
	}
}

func TestSlidingWindow_DefaultWindowSize(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.SlidingWindowStrategy{} // WindowSize = 0 -> defaults to 10
	messages := makeMessages(20)
	res := s.Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if !res.Triggered {
		t.Fatal("expected triggered")
	}
	count := 0
	for _, m := range res.Compacted {
		if m.Role != chat.ChatRoleSystem || (m.Role == chat.ChatRoleSystem && m.ID != "cm_compaction_summary") {
			count++
		}
	}
	if count != 10 {
		t.Fatalf("non-system messages = %d, want 10 (default window)", count)
	}
}

func TestSlidingWindow_PreservesLatestUserMessage(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.SlidingWindowStrategy{WindowSize: 2}
	messages := makeMessages(12)
	latestMsg := messages[len(messages)-1]
	if latestMsg.Role != chat.ChatRoleUser {
		// Force last message to be user
		latestMsg.Role = chat.ChatRoleUser
		messages[len(messages)-1] = latestMsg
	}
	res := s.Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if !res.Triggered {
		t.Fatal("expected triggered")
	}
	found := false
	for _, m := range res.Compacted {
		if m.ID == latestMsg.ID {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("latest user message not preserved in sliding window")
	}
}

func TestSlidingWindow_ShouldCompact(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.SlidingWindowStrategy{WindowSize: 3}
	messages := []chat.ChatMessage{
		smsg(chat.ChatRoleUser, "first verbose "+strings.Repeat("x", 500), 50000, 20000),
		smsg(chat.ChatRoleAssistant, "intermediate "+strings.Repeat("y", 500), 20000, 9999),
		smsg(chat.ChatRoleUser, "latest prompt", 1, 0),
	}
	if !s.ShouldCompact(messages, 128000, governance.DefaultCompactionThresholdRatio) {
		t.Fatal("ShouldCompact = false at 70%+, want true")
	}
}

// --- S4: NoOpStrategy --------------------------------------------------------

func TestNoOp_NeverTriggers(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.NoOpStrategy{}
	messages := []chat.ChatMessage{
		smsg(chat.ChatRoleUser, "first verbose "+strings.Repeat("x", 500), 50000, 20000),
		smsg(chat.ChatRoleAssistant, "intermediate "+strings.Repeat("y", 500), 20000, 9999),
		smsg(chat.ChatRoleUser, "latest prompt", 1, 0),
	}
	res := s.Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if res.Triggered {
		t.Fatal("NoOp should never trigger compaction")
	}
	if len(res.Compacted) != len(messages) {
		t.Fatalf("Compacted len = %d, want %d", len(res.Compacted), len(messages))
	}
}

func TestNoOp_ShouldCompactAlwaysFalse(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.NoOpStrategy{}
	messages := []chat.ChatMessage{
		smsg(chat.ChatRoleUser, "first verbose "+strings.Repeat("x", 500), 50000, 20000),
		smsg(chat.ChatRoleAssistant, "intermediate "+strings.Repeat("y", 500), 20000, 9999),
	}
	if s.ShouldCompact(messages, 128000, governance.DefaultCompactionThresholdRatio) {
		t.Fatal("NoOp.ShouldCompact should always return false")
	}
}

func TestNoOp_ReturnsCopy(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.NoOpStrategy{}
	messages := []chat.ChatMessage{
		smsg(chat.ChatRoleUser, "hello", 10, 5),
	}
	res := s.Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	// Mutate original; result should not change.
	messages[0].Content = "mutated"
	if res.Compacted[0].Content == "mutated" {
		t.Fatal("NoOp should return a copy, not the original slice")
	}
}

// --- S5: CompactService integration ------------------------------------------

func TestCompactService_DefaultStrategy(t *testing.T) {
	svc := compact_context.NewCompactService(nil)
	if svc.Strategy.Name() != "anchor-preserving" {
		t.Fatalf("default strategy = %q, want %q", svc.Strategy.Name(), "anchor-preserving")
	}
}

func TestCompactService_CustomStrategy(t *testing.T) {
	strategyMsgCounter = 0
	svc := compact_context.NewCompactService(&compact_context.NoOpStrategy{})
	if svc.Strategy.Name() != "noop" {
		t.Fatalf("strategy = %q, want %q", svc.Strategy.Name(), "noop")
	}
	messages := []chat.ChatMessage{
		smsg(chat.ChatRoleUser, "first verbose "+strings.Repeat("x", 500), 50000, 20000),
		smsg(chat.ChatRoleAssistant, "intermediate "+strings.Repeat("y", 500), 20000, 9999),
	}
	res := svc.Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if res.Triggered {
		t.Fatal("NoOp strategy should not trigger")
	}
}

func TestCompactService_DelegatesShouldCompact(t *testing.T) {
	strategyMsgCounter = 0
	svc := compact_context.NewCompactService(&compact_context.NoOpStrategy{})
	messages := []chat.ChatMessage{
		smsg(chat.ChatRoleUser, "first verbose "+strings.Repeat("x", 500), 50000, 20000),
	}
	if svc.ShouldCompact(messages, 128000, governance.DefaultCompactionThresholdRatio) {
		t.Fatal("ShouldCompact should delegate to NoOp and return false")
	}
}

func TestCompactService_AnchorPreservingViaService(t *testing.T) {
	strategyMsgCounter = 0
	svc := compact_context.NewCompactService(&compact_context.AnchorPreservingStrategy{})
	systemMsg := smsg(chat.ChatRoleSystem, "system rules", 100, 0)
	messages := []chat.ChatMessage{
		systemMsg,
		smsg(chat.ChatRoleUser, "first verbose "+strings.Repeat("x", 500), 50000, 20000),
		smsg(chat.ChatRoleAssistant, "intermediate "+strings.Repeat("y", 500), 20000, 9999),
		smsg(chat.ChatRoleUser, "latest prompt", 1, 0),
	}
	res := svc.Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if !res.Triggered {
		t.Fatal("expected triggered")
	}
	found := false
	for _, m := range res.Compacted {
		if m.ID == systemMsg.ID && m.Content == systemMsg.Content {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("system anchor not preserved via CompactService")
	}
}

// --- Fallback safety ---------------------------------------------------------

func TestAnchorPreserving_FallbackSafety_EmptyMessages(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.AnchorPreservingStrategy{}
	res := s.Compact(nil, 128000, governance.DefaultCompactionThresholdRatio)
	if res.Triggered {
		t.Fatal("nil messages should not trigger")
	}
	if res.Compacted == nil {
		t.Fatal("Compacted should be empty slice, not nil")
	}
}

func TestSlidingWindow_FallbackSafety_EmptyMessages(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.SlidingWindowStrategy{WindowSize: 3}
	res := s.Compact(nil, 128000, governance.DefaultCompactionThresholdRatio)
	if res.Triggered {
		t.Fatal("nil messages should not trigger")
	}
	if res.Compacted == nil {
		t.Fatal("Compacted should be empty slice, not nil")
	}
}

func TestNoOp_FallbackSafety_EmptyMessages(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.NoOpStrategy{}
	res := s.Compact(nil, 128000, governance.DefaultCompactionThresholdRatio)
	if res.Triggered {
		t.Fatal("nil messages should not trigger")
	}
	if res.Compacted == nil {
		t.Fatal("Compacted should be empty slice, not nil")
	}
}

// --- Anchor guarantee: must not, never, do not touch -------------------------

func TestAnchorPreserving_PreservesNeverDirective(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.AnchorPreservingStrategy{}
	neverMsg := smsg(chat.ChatRoleUser, "never modify the database schema", 100, 0)
	messages := []chat.ChatMessage{
		smsg(chat.ChatRoleSystem, "system rules", 100, 0),
		smsg(chat.ChatRoleUser, "first verbose "+strings.Repeat("x", 500), 50000, 20000),
		smsg(chat.ChatRoleAssistant, "intermediate "+strings.Repeat("y", 500), 20000, 9999),
		neverMsg,
	}
	res := s.Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if !res.Triggered {
		t.Fatal("expected triggered")
	}
	found := false
	for _, m := range res.Compacted {
		if m.ID == neverMsg.ID && m.Content == neverMsg.Content {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("'never' directive not preserved as anchor")
	}
}

func TestAnchorPreserving_PreservesMustNotDirective(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.AnchorPreservingStrategy{}
	mustNotMsg := smsg(chat.ChatRoleUser, "you must not delete user data", 100, 0)
	messages := []chat.ChatMessage{
		smsg(chat.ChatRoleSystem, "system rules", 100, 0),
		smsg(chat.ChatRoleUser, "first verbose "+strings.Repeat("x", 500), 50000, 20000),
		smsg(chat.ChatRoleAssistant, "intermediate "+strings.Repeat("y", 500), 20000, 9999),
		mustNotMsg,
	}
	res := s.Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if !res.Triggered {
		t.Fatal("expected triggered")
	}
	found := false
	for _, m := range res.Compacted {
		if m.ID == mustNotMsg.ID && m.Content == mustNotMsg.Content {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("'must not' directive not preserved as anchor")
	}
}

func TestAnchorPreserving_PreservesDoNotTouchDirective(t *testing.T) {
	strategyMsgCounter = 0
	s := &compact_context.AnchorPreservingStrategy{}
	doNotMsg := smsg(chat.ChatRoleUser, "do not touch the thesis files", 100, 0)
	messages := []chat.ChatMessage{
		smsg(chat.ChatRoleSystem, "system rules", 100, 0),
		smsg(chat.ChatRoleUser, "first verbose "+strings.Repeat("x", 500), 50000, 20000),
		smsg(chat.ChatRoleAssistant, "intermediate "+strings.Repeat("y", 500), 20000, 9999),
		doNotMsg,
	}
	res := s.Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if !res.Triggered {
		t.Fatal("expected triggered")
	}
	found := false
	for _, m := range res.Compacted {
		if m.ID == doNotMsg.ID && m.Content == doNotMsg.Content {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("'do not touch' directive not preserved as anchor")
	}
}
