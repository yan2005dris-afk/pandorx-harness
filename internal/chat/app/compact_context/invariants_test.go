package compact_context_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/chat/app/compact_context"
	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func turn(id string, role chat.ChatRole, content string, tokensIn, tokensOut int) chat.ChatMessage {
	return chat.ChatMessage{ID: id, SessionID: "s", Role: role, Content: content,
		TokensIn: tokensIn, TokensOut: tokensOut, CreatedAt: time.Now().UTC()}
}

func idsOf(messages []chat.ChatMessage) []string {
	ids := make([]string, len(messages))
	for i, m := range messages {
		ids[i] = m.ID
	}
	return ids
}

func containsID(messages []chat.ChatMessage, id string) bool {
	return slices.Contains(idsOf(messages), id)
}

// TestCompactionInvariants covers ADR 0045 D4: the summary replaces its range
// with provenance, the budget is rechecked, formal turns survive and a
// compaction that does not shrink the context returns the original.
func TestCompactionInvariants(t *testing.T) {
	plan := chat.ChatMessage{ID: "plan1", SessionID: "s", Role: chat.ChatRoleAssistant, Formal: true,
		Content: "Plan (lineage lin-1):\n\nel plan\n\nDecidí explícitamente: `/planner approve`."}
	decision := chat.ChatMessage{ID: "decision1", Role: chat.ChatRoleUser, Content: "/planner approve"}
	errTurn := chat.ChatMessage{ID: "error1", Role: chat.ChatRoleAssistant, Content: "Error al ejecutar el flujo: boom"}
	messages := []chat.ChatMessage{
		turn("s0", chat.ChatRoleSystem, "system rules", 1000, 0),
		turn("u1", chat.ChatRoleUser, strings.Repeat("a", 4000), 50000, 0),
		turn("a1", chat.ChatRoleAssistant, strings.Repeat("b", 4000), 50000, 0),
		plan,
		turn("a2", chat.ChatRoleAssistant, strings.Repeat("c", 4000), 50000, 0),
		decision,
		turn("a3", chat.ChatRoleAssistant, strings.Repeat("d", 4000), 50000, 0),
		errTurn,
		turn("u2", chat.ChatRoleUser, "latest prompt", 1, 0),
	}
	svc := compact_context.NewCompactService(nil)
	res := svc.Compact(messages, 128000, governance.DefaultCompactionThresholdRatio)
	if !res.Triggered || res.Artifact == nil || res.Artifact.Compaction == nil {
		t.Fatalf("Triggered=%v Artifact=%v (reason %q)", res.Triggered, res.Artifact, res.Reason)
	}

	ref := res.Artifact.Compaction
	if !slices.Equal(ref.Replaces, []string{"u1", "a1"}) || len(ref.SourceHashes) != 2 {
		t.Fatalf("provenance = %+v", ref)
	}
	for i, hash := range ref.SourceHashes {
		if len(hash) != 64 {
			t.Errorf("source hash %d = %q, want a sha256 hex digest", i, hash)
		}
	}
	if ref.TokensBefore != 100000 || ref.TokensAfter <= 0 || ref.TokensAfter >= ref.TokensBefore ||
		ref.Budget != 128000 || ref.Threshold != 89600 {
		t.Fatalf("provenance tokens/budget = %+v", ref)
	}

	if len(res.Compacted) != len(messages)-len(ref.Replaces)+1 {
		t.Fatalf("Compacted len = %d", len(res.Compacted))
	}
	for _, id := range ref.Replaces {
		if containsID(res.Compacted, id) {
			t.Errorf("compacted range still replays %q next to its summary", id)
		}
	}
	if res.Artifact.Role != chat.ChatRoleSystem || !containsID(res.Compacted, res.Artifact.ID) {
		t.Fatalf("artifact = %+v, want a system turn inside the view", res.Artifact)
	}
	if res.AfterTokens >= res.TotalTokens || res.AfterTokens != compact_context.EstimateTokens(res.Compacted) {
		t.Fatalf("AfterTokens = %d, TotalTokens = %d", res.AfterTokens, res.TotalTokens)
	}
	if res.AfterTokens < res.Threshold {
		t.Fatalf("AfterTokens = %d, want the fixture still over threshold %d", res.AfterTokens, res.Threshold)
	}

	for _, want := range []chat.ChatMessage{plan, decision, errTurn} {
		found := false
		for _, got := range res.Compacted {
			found = found || (got.ID == want.ID && got.Role == want.Role && got.Content == want.Content)
		}
		if !found {
			t.Errorf("formal turn %q was lost or changed", want.ID)
		}
	}

	tiny := []chat.ChatMessage{
		turn("t1", chat.ChatRoleUser, "short", 10, 0),
		turn("t2", chat.ChatRoleAssistant, "also short", 10, 0),
		turn("t3", chat.ChatRoleUser, "latest", 1, 0),
	}
	fallback := svc.ManualCompact(tiny, 128000, governance.DefaultCompactionThresholdRatio)
	if fallback.Triggered || fallback.Reason == "" || !slices.Equal(idsOf(fallback.Compacted), idsOf(tiny)) {
		t.Fatalf("fallback = %+v, want the original untriggered with a reason", fallback)
	}
	if grown := (compact_context.NewCompactService(growingStrategy{})).Compact(tiny, 128000, governance.DefaultCompactionThresholdRatio); grown.Triggered {
		t.Fatalf("a growing strategy was accepted: %+v", grown)
	}
}

type growingStrategy struct{}

func (growingStrategy) Name() string                                        { return "growing" }
func (growingStrategy) ShouldCompact([]chat.ChatMessage, int, float64) bool { return true }

func (growingStrategy) Compact(messages []chat.ChatMessage, _ int, _ float64) compact_context.CompactionResult {
	out := append(append([]chat.ChatMessage(nil), messages...), turn("extra", chat.ChatRoleAssistant, strings.Repeat("x", 4000), 0, 0))
	return compact_context.CompactionResult{Triggered: true, TotalTokens: compact_context.EstimateTokens(messages), Compacted: out, Threshold: 1}
}
