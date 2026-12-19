package compact_context

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
)

// CompactionTriggered is the event kind emitted when context compaction runs.
const CompactionTriggered = "CompactionTriggered"

// SummaryIDPrefix names the artifact a compaction writes in place of its
// range. The id derives from the session and the range, so a retry is
// idempotent.
const SummaryIDPrefix = "cm_summary_"

// CompactionEvent is the traceable record emitted into the session/lineage
// event bus when compaction triggers (S4).
type CompactionEvent struct {
	Kind      string `json:"kind"`
	SessionID string `json:"session_id,omitempty"`
	Total     int    `json:"total_tokens"`
	Threshold int    `json:"threshold_tokens"`
	Manual    bool   `json:"manual"`
}

// CompactionResult is the outcome of a compaction attempt. Triggered is true
// only when the effective context became strictly smaller; otherwise the
// original history comes back with a Reason (ADR 0045 D4). On success,
// Artifact is the summary turn to persist, with the range it replaces.
type CompactionResult struct {
	Triggered   bool               `json:"triggered"`
	Manual      bool               `json:"manual"`
	TotalTokens int                `json:"total_tokens"`
	AfterTokens int                `json:"after_tokens"`
	Threshold   int                `json:"threshold_tokens"`
	Compacted   []chat.ChatMessage `json:"compacted"`
	Summary     string             `json:"summary"`
	Artifact    *chat.ChatMessage  `json:"artifact,omitempty"`
	Reason      string             `json:"reason,omitempty"`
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

// IsFormal reports whether m is a formal turn of the PDD flow (requirement,
// plan, decision, result or error). Formal turns and their identity are never
// compacted (ADR 0045 D4). Turns stored before the marker existed are
// recognized by the shape saveFormalTurns wrote.
func IsFormal(m chat.ChatMessage) bool {
	if m.Formal {
		return true
	}
	content := strings.TrimSpace(m.Content)
	switch m.Role {
	case chat.ChatRoleAssistant:
		if strings.HasPrefix(content, "Plan (") && strings.Contains(content, "Decidí explícitamente:") {
			return true
		}
		if m.LineageID != "" && m.Provider == "" {
			// A sealed flow turn: it carries lineage and no provider
			// provenance. Over-preserving is safe; losing it is not.
			return true
		}
		return strings.HasPrefix(content, "Error al ejecutar el flujo:")
	case chat.ChatRoleUser:
		lower := strings.ToLower(content)
		return strings.HasPrefix(lower, "/planner approve") ||
			strings.HasPrefix(lower, "/planner changes") ||
			strings.HasPrefix(lower, "/planner reject")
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

// EffectiveMessages projects the stored conversation onto the replay view: a
// compaction artifact replaces the range it references, so the summary never
// travels next to what it summarized. The originals stay in the store and
// every message that is not replaced keeps its identity and order.
func EffectiveMessages(messages []chat.ChatMessage) []chat.ChatMessage {
	if len(messages) == 0 {
		return []chat.ChatMessage{}
	}
	replaced := map[string]bool{}
	for _, m := range messages {
		if m.Compaction != nil {
			for _, id := range m.Compaction.Replaces {
				replaced[id] = true
			}
		}
	}
	if len(replaced) == 0 {
		return copyMessages(messages)
	}
	out := make([]chat.ChatMessage, 0, len(messages))
	for _, m := range messages {
		if replaced[m.ID] {
			continue
		}
		out = append(out, m)
	}
	return out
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

// Compact delegates to the configured strategy and enforces the invariants
// even for a custom strategy: a result that does not shrink the context is
// discarded in favor of the original history.
func (svc *CompactService) Compact(messages []chat.ChatMessage, maxContextTokens int, ratio float64) CompactionResult {
	return neverWorse(messages, svc.Strategy.Compact(messages, maxContextTokens, ratio))
}

// ManualCompact forces compaction regardless of the threshold, with the same
// invariants as Compact.
func (svc *CompactService) ManualCompact(messages []chat.ChatMessage, maxContextTokens int, ratio float64) CompactionResult {
	budget := BudgetFor(messages, maxContextTokens, ratio)
	return neverWorse(messages, compact(messages, budget, true))
}

// ShouldCompact delegates to the configured strategy.
func (svc *CompactService) ShouldCompact(messages []chat.ChatMessage, maxContextTokens int, ratio float64) bool {
	return svc.Strategy.ShouldCompact(messages, maxContextTokens, ratio)
}

// compact replaces the largest contiguous run of non-anchor, non-formal turns
// with one summary artifact. The artifact references the range it replaces and
// the effective total is checked before the result is accepted.
func compact(messages []chat.ChatMessage, budget TokenBudget, manual bool) CompactionResult {
	latestID := LatestUserID(messages)
	start, end, ok := largestCompactableRange(messages, latestID)
	if !ok {
		return notCompacted(messages, manual, budget.Threshold,
			"nothing to summarize: every turn is an anchor or a formal turn")
	}
	rangeMsgs := messages[start:end]
	artifact := buildArtifact(messages, rangeMsgs, budget)

	out := make([]chat.ChatMessage, 0, len(messages)-(end-start)+1)
	out = append(out, messages[:start]...)
	out = append(out, artifact)
	out = append(out, messages[end:]...)

	after := EstimateTokens(out)
	return neverWorse(messages, CompactionResult{
		Triggered:   true,
		Manual:      manual,
		TotalTokens: budget.Total,
		AfterTokens: after,
		Threshold:   budget.Threshold,
		Compacted:   out,
		Summary:     artifact.Content,
		Artifact:    &artifact,
		Event: CompactionEvent{
			Kind:      CompactionTriggered,
			SessionID: sessionIDOf(messages),
			Total:     budget.Total,
			Threshold: budget.Threshold,
			Manual:    manual,
		},
	})
}

// neverWorse enforces ADR 0045 D4: a triggered compaction is accepted only
// when the effective context is strictly smaller.
func neverWorse(messages []chat.ChatMessage, res CompactionResult) CompactionResult {
	if !res.Triggered {
		return res
	}
	before := res.TotalTokens
	if before <= 0 {
		before = EstimateTokens(messages)
	}
	if len(messages) > 0 && len(res.Compacted) == 0 {
		return notCompacted(messages, res.Manual, res.Threshold, "compaction would drop the whole context")
	}
	for _, m := range messages {
		if IsFormal(m) && !survives(res.Compacted, m) {
			return notCompacted(messages, res.Manual, res.Threshold, fmt.Sprintf("compaction would drop formal turn %q", m.ID))
		}
	}
	after := EstimateTokens(res.Compacted)
	if after >= before {
		return notCompacted(messages, res.Manual, res.Threshold,
			fmt.Sprintf("compaction would not reduce the context (%d >= %d tokens)", after, before))
	}
	res.TotalTokens = before
	res.AfterTokens = after
	res.Event.Total = before
	return res
}

// survives reports whether the compacted view keeps want verbatim.
func survives(compacted []chat.ChatMessage, want chat.ChatMessage) bool {
	for _, got := range compacted {
		if got.ID == want.ID && got.Role == want.Role && got.Content == want.Content {
			return true
		}
	}
	return false
}

// notCompacted returns the original history untouched.
func notCompacted(messages []chat.ChatMessage, manual bool, threshold int, reason string) CompactionResult {
	total := EstimateTokens(messages)
	return CompactionResult{
		Triggered:   false,
		Manual:      manual,
		TotalTokens: total,
		AfterTokens: total,
		Threshold:   threshold,
		Compacted:   copyMessages(messages),
		Reason:      reason,
		Event: CompactionEvent{
			SessionID: sessionIDOf(messages),
			Total:     total,
			Threshold: threshold,
			Manual:    manual,
		},
	}
}

// largestCompactableRange returns the contiguous run of compactable turns with
// the most tokens. Anchors and formal turns split the runs.
func largestCompactableRange(messages []chat.ChatMessage, latestUserID string) (start, end int, ok bool) {
	bestTokens := -1
	for i := 0; i < len(messages); {
		if !isCompactable(messages[i], latestUserID) {
			i++
			continue
		}
		j, tokens := i, 0
		for j < len(messages) && isCompactable(messages[j], latestUserID) {
			tokens += EstimateTokens(messages[j : j+1])
			j++
		}
		if tokens > bestTokens {
			bestTokens, start, end, ok = tokens, i, j, true
		}
		i = j
	}
	return start, end, ok
}

func isCompactable(m chat.ChatMessage, latestUserID string) bool {
	return !IsAnchor(m, latestUserID) && !IsFormal(m)
}

// buildArtifact creates the summary turn with the provenance of its range.
func buildArtifact(messages, rangeMsgs []chat.ChatMessage, budget TokenBudget) chat.ChatMessage {
	ref := &chat.CompactionRef{
		Replaces:     make([]string, len(rangeMsgs)),
		SourceHashes: make([]string, len(rangeMsgs)),
		TokensBefore: EstimateTokens(rangeMsgs),
		Budget:       budget.Max,
		Threshold:    budget.Threshold,
	}
	for i, m := range rangeMsgs {
		ref.Replaces[i] = m.ID
		ref.SourceHashes[i] = contentHash(m)
	}
	summary := summarize(rangeMsgs, ref)
	ref.TokensAfter = (len(summary) + 3) / 4
	return chat.ChatMessage{
		ID:         summaryID(sessionIDOf(messages), ref.Replaces),
		SessionID:  sessionIDOf(messages),
		Role:       chat.ChatRoleSystem,
		Content:    summary,
		Compaction: ref,
		CreatedAt:  createdAtOf(rangeMsgs),
	}
}

// summaryID is deterministic for one session and range.
func summaryID(sessionID string, ids []string) string {
	h := sha256.New()
	h.Write([]byte(sessionID))
	for _, id := range ids {
		h.Write([]byte{0})
		h.Write([]byte(id))
	}
	return SummaryIDPrefix + hex.EncodeToString(h.Sum(nil)[:8])
}

// contentHash identifies a source turn without storing its content.
func contentHash(m chat.ChatMessage) string {
	sum := sha256.Sum256([]byte(m.ID + "\x00" + string(m.Role) + "\x00" + m.Content))
	return hex.EncodeToString(sum[:])
}

func summarize(rangeMsgs []chat.ChatMessage, ref *chat.CompactionRef) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Compacted %d turn(s) into this summary (tokens=%d budget=%d threshold=%d).",
		len(rangeMsgs), ref.TokensBefore, ref.Budget, ref.Threshold)
	limit := len(rangeMsgs)
	if limit > 10 {
		limit = 10
	}
	for i := 0; i < limit; i++ {
		m := rangeMsgs[i]
		line := strings.Join(strings.Fields(m.Content), " ")
		if len(line) > 80 {
			line = line[:80] + "…"
		}
		fmt.Fprintf(&b, "\n- %s %s [%s]: %s", m.Role, m.ID, ref.SourceHashes[i][:8], line)
	}
	if len(rangeMsgs) > limit {
		fmt.Fprintf(&b, "\n- …and %d more turn(s); their ids and hashes are in the provenance.", len(rangeMsgs)-limit)
	}
	return b.String()
}

func createdAtOf(messages []chat.ChatMessage) time.Time {
	if latest := messages[len(messages)-1].CreatedAt; !latest.IsZero() {
		return latest
	}
	return time.Now().UTC()
}

func sessionIDOf(messages []chat.ChatMessage) string {
	if len(messages) > 0 {
		return messages[0].SessionID
	}
	return ""
}
