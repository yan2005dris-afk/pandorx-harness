package compact_context_test

import (
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/chat/app/compact_context"
	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

var msgCounter int

func msg(role chat.ChatRole, content string, tokensIn, tokensOut int) chat.ChatMessage {
	msgCounter++
	return chat.ChatMessage{
		ID:        "m_" + string(rune('a'+msgCounter%26)) + string(rune('0'+msgCounter%10)) + "_" + string(rune('a'+(msgCounter/10)%26)),
		SessionID: "s1",
		Role:      role,
		Content:   content,
		TokensIn:  tokensIn,
		TokensOut: tokensOut,
		CreatedAt: time.Now().UTC(),
	}
}

func TestDefaultCompactionThresholdRatioIs070(t *testing.T) {
	if governance.DefaultCompactionThresholdRatio != 0.70 {
		t.Fatalf("DefaultCompactionThresholdRatio = %v, want 0.70", governance.DefaultCompactionThresholdRatio)
	}
}

func TestCatalogMaxContextTokensPopulated(t *testing.T) {
	catalog := governance.DefaultModelCatalog()
	if len(catalog) == 0 {
		t.Fatal("catalog empty")
	}
	for _, e := range catalog {
		if e.MaxContextTokens <= 0 {
			t.Fatalf("model %q has MaxContextTokens=%d, want >0", e.ID, e.MaxContextTokens)
		}
	}
	// Spot-check sensible families.
	byID := map[string]int{}
	for _, e := range catalog {
		byID[e.ID] = e.MaxContextTokens
	}
	if byID["claude-sonnet-4-6"] != 200000 {
		t.Fatalf("claude-sonnet-4-6 MaxContextTokens=%d, want 200000", byID["claude-sonnet-4-6"])
	}
	if byID["gemini-3.8-flash-medium"] != 1000000 {
		t.Fatalf("gemini flash MaxContextTokens=%d, want 1000000", byID["gemini-3.8-flash-medium"])
	}
	if byID["gpt-6-sol"] != 128000 {
		t.Fatalf("gpt-6-sol MaxContextTokens=%d, want 128000", byID["gpt-6-sol"])
	}
}

func TestThresholdCalculationAcrossModelSizes(t *testing.T) {
	cases := []struct {
		max  int
		want int
	}{
		{32000, 22400},
		{128000, 89600},
		{200000, 140000},
		{1000000, 700000},
	}
	for _, tc := range cases {
		if got := compact_context.CompactionThreshold(tc.max, governance.DefaultCompactionThresholdRatio); got != tc.want {
			t.Fatalf("compact_context.CompactionThreshold(%d) = %d, want %d", tc.max, got, tc.want)
		}
		if !compact_context.ShouldCompact(tc.want, tc.max, governance.DefaultCompactionThresholdRatio) {
			t.Fatalf("compact_context.ShouldCompact(%d, %d) = false, want true", tc.want, tc.max)
		}
		if compact_context.ShouldCompact(tc.want-1, tc.max, governance.DefaultCompactionThresholdRatio) {
			t.Fatalf("compact_context.ShouldCompact(%d, %d) = true, want false", tc.want-1, tc.max)
		}
	}
}

func TestNoCompactionBelowThreshold(t *testing.T) {
	messages := []chat.ChatMessage{
		msg(chat.ChatRoleUser, "hello world", 10, 5),
		msg(chat.ChatRoleAssistant, "hi there", 20, 10),
	}
	res := compact_context.NewCompactService(nil).Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if res.Triggered {
		t.Fatalf("Triggered = true below threshold, want false")
	}
	if len(res.Compacted) != len(messages) {
		t.Fatalf("Compacted len = %d, want %d", len(res.Compacted), len(messages))
	}
}

func TestAutomaticTriggerAt70Percent(t *testing.T) {
	messages := []chat.ChatMessage{
		msg(chat.ChatRoleUser, "first verbose tool output with lots of log lines "+strings.Repeat("x", 500), 50000, 20000),
		msg(chat.ChatRoleAssistant, "intermediate answer "+strings.Repeat("y", 500), 20000, 9999),
		msg(chat.ChatRoleUser, "latest prompt", 1, 0),
	}
	// 100000 total crosses 89600 (70% of 128000).
	res := compact_context.NewCompactService(nil).Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if !res.Triggered {
		t.Fatal("Triggered = false at 70%+, want true")
	}
	if res.TotalTokens != 100000 {
		t.Fatalf("TotalTokens = %d, want 100000", res.TotalTokens)
	}
	if res.Threshold != 89600 {
		t.Fatalf("Threshold = %d, want 89600", res.Threshold)
	}
	if res.Event.Kind != compact_context.CompactionTriggered {
		t.Fatalf("Event.Kind = %q, want %q", res.Event.Kind, compact_context.CompactionTriggered)
	}
	if len(res.Compacted) >= len(messages) {
		t.Fatalf("Compacted len = %d, want fewer than %d after compaction", len(res.Compacted), len(messages))
	}
}

func TestAnchorRetentionWithoutTruncation(t *testing.T) {
	taskSpec := "## Specs\nS1: do X\nS2: do Y with never drop this constraint: pdd/tasks/auto-context-compaction-trigger.md"
	plan := "Approved plan: pdd/active/auto-context-compaction-trigger/plan.md — do not touch internal/governance/catalog.go schema"
	invariant := "User instruction: never delete stored data; architectural constraint: Risk: none"
	latest := "latest user message — implement now"
	messages := []chat.ChatMessage{
		msg(chat.ChatRoleSystem, invariant, 1000, 0),
		msg(chat.ChatRoleUser, taskSpec, 1000, 0),
		msg(chat.ChatRoleUser, plan, 1000, 0),
		msg(chat.ChatRoleUser, "verbose tool output "+strings.Repeat("log ", 200), 60000, 30000),
		msg(chat.ChatRoleAssistant, "intermediate chatter "+strings.Repeat("z ", 200), 30000, 20000),
		msg(chat.ChatRoleUser, latest, 500, 0),
	}
	res := compact_context.NewCompactService(nil).Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if !res.Triggered {
		t.Fatal("Triggered = false, want true")
	}
	joined := joinContents(res.Compacted)
	for _, want := range []string{taskSpec, plan, invariant, latest} {
		if !strings.Contains(joined, want) {
			t.Fatalf("anchor %q missing in compacted output:\n%s", want, joined)
		}
	}
	// Verbose intermediate content must be distilled, not kept verbatim in full.
	if strings.Contains(joined, strings.Repeat("log ", 200)) {
		t.Fatal("verbose intermediate output was not distilled")
	}
}

func TestManualCompactCommand(t *testing.T) {
	if !compact_context.IsCompactCommand("/compact") {
		t.Fatal("compact_context.IsCompactCommand(/compact) = false")
	}
	if !compact_context.IsCompactCommand("  /compact  ") {
		t.Fatal("compact_context.IsCompactCommand with spaces = false")
	}
	if compact_context.IsCompactCommand("please compact") {
		t.Fatal("compact_context.IsCompactCommand(please compact) = true, want false")
	}
	// A history too small to shrink is returned untouched: manual compaction
	// never makes the context bigger.
	messages := []chat.ChatMessage{
		msg(chat.ChatRoleUser, "small history", 10, 5),
		msg(chat.ChatRoleAssistant, "small answer", 10, 5),
	}
	res := compact_context.NewCompactService(nil).ManualCompact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if res.Triggered {
		t.Fatal("compact_context.ManualCompact Triggered = true on a history it cannot shrink")
	}
	if res.Reason == "" {
		t.Fatal("ManualCompact returned no reason for the fallback")
	}

	// A verbose intermediate range does compact.
	messages = []chat.ChatMessage{
		msg(chat.ChatRoleUser, "requirement", 10, 0),
		msg(chat.ChatRoleAssistant, "verbose "+strings.Repeat("x", 4000), 50000, 20000),
		msg(chat.ChatRoleUser, "latest prompt", 1, 0),
	}
	res = compact_context.NewCompactService(nil).ManualCompact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if !res.Triggered {
		t.Fatal("compact_context.ManualCompact Triggered = false, want true")
	}
	if res.Event.Kind != compact_context.CompactionTriggered {
		t.Fatalf("Event.Kind = %q", res.Event.Kind)
	}
	if !strings.Contains(res.Summary, "Compacted") {
		t.Fatalf("Summary missing compaction note: %q", res.Summary)
	}
}

func TestEstimateTokensFallsBackToContentHeuristic(t *testing.T) {
	messages := []chat.ChatMessage{
		msg(chat.ChatRoleUser, "abcd", 0, 0),
	}
	if got := compact_context.EstimateTokens(messages); got != 1 {
		t.Fatalf("compact_context.EstimateTokens = %d, want 1 for 4 chars", got)
	}
	messages = []chat.ChatMessage{
		msg(chat.ChatRoleUser, "abcd", 100, 50),
	}
	if got := compact_context.EstimateTokens(messages); got != 150 {
		t.Fatalf("compact_context.EstimateTokens with provider counts = %d, want 150", got)
	}
}

func joinContents(messages []chat.ChatMessage) string {
	var b strings.Builder
	for _, m := range messages {
		b.WriteString(m.Content)
		b.WriteString("\n")
	}
	return b.String()
}
