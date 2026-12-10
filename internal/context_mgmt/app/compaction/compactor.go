package compaction

import (
	"fmt"
	"sort"
	"strings"
)

// SchemaCompaction is the JSON schema identifier for compaction artifacts.
const SchemaCompaction = "pandorx.compaction/v1"

// ItemCategory classifies a context item for compaction strategy.
type ItemCategory int

const (
	CategoryUnknown       ItemCategory = iota
	CategoryDecision                   // Architectural decisions, invariants, ADRs
	CategoryTaskCompleted              // Completed tasks with lineage hashes
	CategoryBlocker                    // Active blockers and current state
	CategoryUserRequest                // User instructions and requests
	CategorySystem                     // System prompts and role mandates
	CategoryOther                      // Everything else
)

// ContextItem represents an item in the context history to be compacted.
type ContextItem struct {
	// ID uniquely identifies this item.
	ID string

	// Category classifies the item for compaction strategy.
	Category ItemCategory

	// Content is the raw text of the item.
	Content string

	// Tokens is the estimated token count.
	Tokens int

	// LineageHash is the SHA-256 hash reference for provenance (if applicable).
	LineageHash string

	// FileRef is the file path reference (if applicable).
	FileRef string

	// Priority is the importance rank (higher = more important to preserve).
	Priority int
}

// CompactedContext is the result of deterministic compaction.
type CompactedContext struct {
	// Decisions are the distilled architectural decisions and invariants.
	Decisions []DistilledItem

	// CompletedTasks summarizes completed tasks with lineage references.
	CompletedTasks []DistilledItem

	// Blockers are active blockers and current state.
	Blockers []DistilledItem

	// RecentItems are the most recent context items preserved verbatim.
	RecentItems []ContextItem

	// OriginalTokens is the total token count before compaction.
	OriginalTokens int

	// CompactedTokens is the total token count after compaction.
	CompactedTokens int

	// CompressionRatio is the ratio of compacted to original tokens (0.0–1.0).
	CompressionRatio float64
}

// DistilledItem is a compacted representation of one or more context items.
type DistilledItem struct {
	// Summary is the distilled text.
	Summary string

	// SourceIDs are the IDs of the original items this distillation covers.
	SourceIDs []string

	// LineageHash preserves the provenance hash.
	LineageHash string

	// FileRef preserves the file reference.
	FileRef string

	// Tokens is the estimated token count of the summary.
	Tokens int
}

// Compactor defines the interface for context compaction.
type Compactor interface {
	// Compact takes context items and returns a distilled CompactedContext.
	Compact(items []ContextItem) (*CompactedContext, error)
}

// DeterministicCompactor implements Compactor using a rule-based,
// deterministic algorithm that distills decisions, completed tasks,
// and blockers while preserving recent items verbatim.
type DeterministicCompactor struct {
	// RecentItemCount is how many recent items to preserve verbatim.
	RecentItemCount int

	// MaxSummaryLength limits the length of each distilled summary.
	MaxSummaryLength int
}

// Ensure DeterministicCompactor implements Compactor at compile time.
var _ Compactor = (*DeterministicCompactor)(nil)

// NewDeterministicCompactor creates a compactor with sensible defaults.
func NewDeterministicCompactor() *DeterministicCompactor {
	return &DeterministicCompactor{
		RecentItemCount:  5,
		MaxSummaryLength: 500,
	}
}

// Compact distills context items into a CompactedContext.
//
// Algorithm:
// 1. Separate items by category.
// 2. Distill decisions, completed tasks, and blockers into summaries.
// 3. Preserve the N most recent items verbatim.
// 4. Compute compression metrics.
func (dc *DeterministicCompactor) Compact(items []ContextItem) (*CompactedContext, error) {
	if dc == nil {
		return nil, fmt.Errorf("compaction: Compactor is nil")
	}

	// Calculate original token count.
	originalTokens := 0
	for _, item := range items {
		originalTokens += item.Tokens
	}

	// Categorize items.
	var decisions []ContextItem
	var completed []ContextItem
	var blockers []ContextItem
	var others []ContextItem

	for _, item := range items {
		switch item.Category {
		case CategoryDecision:
			decisions = append(decisions, item)
		case CategoryTaskCompleted:
			completed = append(completed, item)
		case CategoryBlocker:
			blockers = append(blockers, item)
		default:
			others = append(others, item)
		}
	}

	// Distill each category.
	decisionsDistilled := dc.distillItems(decisions)
	completedDistilled := dc.distillItems(completed)
	blockersDistilled := dc.distillItems(blockers)

	// Preserve recent items verbatim (from others, excluding already categorized).
	recent := dc.selectRecent(others)

	// Calculate compacted token count.
	compactedTokens := 0
	for _, d := range decisionsDistilled {
		compactedTokens += d.Tokens
	}
	for _, d := range completedDistilled {
		compactedTokens += d.Tokens
	}
	for _, d := range blockersDistilled {
		compactedTokens += d.Tokens
	}
	for _, r := range recent {
		compactedTokens += r.Tokens
	}

	ratio := 1.0
	if originalTokens > 0 {
		ratio = float64(compactedTokens) / float64(originalTokens)
	}

	return &CompactedContext{
		Decisions:        decisionsDistilled,
		CompletedTasks:   completedDistilled,
		Blockers:         blockersDistilled,
		RecentItems:      recent,
		OriginalTokens:   originalTokens,
		CompactedTokens:  compactedTokens,
		CompressionRatio: ratio,
	}, nil
}

// distillItems creates distilled summaries from a group of context items.
func (dc *DeterministicCompactor) distillItems(items []ContextItem) []DistilledItem {
	if len(items) == 0 {
		return nil
	}

	// Sort by priority (descending) to preserve the most important first.
	sorted := make([]ContextItem, len(items))
	copy(sorted, items)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Priority > sorted[j].Priority
	})

	var distilled []DistilledItem
	var groupIDs []string
	var groupHashes []string
	var groupRefs []string
	var groupContent []string

	for _, item := range sorted {
		groupIDs = append(groupIDs, item.ID)
		if item.LineageHash != "" {
			groupHashes = append(groupHashes, item.LineageHash)
		}
		if item.FileRef != "" {
			groupRefs = append(groupRefs, item.FileRef)
		}
		groupContent = append(groupContent, item.Content)

		// Group items until we hit the summary length limit.
		summary := strings.Join(groupContent, "\n")
		if len(summary) > dc.MaxSummaryLength && len(groupContent) > 1 {
			// Finalize this group.
			distilled = append(distilled, dc.makeDistilled(groupIDs, groupHashes, groupRefs, groupContent))
			groupIDs, groupHashes, groupRefs, groupContent = nil, nil, nil, nil
		}
	}

	// Add remaining items.
	if len(groupIDs) > 0 {
		distilled = append(distilled, dc.makeDistilled(groupIDs, groupHashes, groupRefs, groupContent))
	}

	return distilled
}

// makeDistilled creates a single DistilledItem from grouped content.
func (dc *DeterministicCompactor) makeDistilled(ids []string, hashes, refs []string, content []string) DistilledItem {
	joined := strings.Join(content, "\n")
	summary := truncateWithEllipsis(joined, dc.MaxSummaryLength)

	tokens := estimateTokens(summary)

	hash := ""
	if len(hashes) > 0 {
		hash = hashes[0]
	}

	ref := ""
	if len(refs) > 0 {
		ref = refs[0]
	}

	return DistilledItem{
		Summary:     summary,
		SourceIDs:   ids,
		LineageHash: hash,
		FileRef:     ref,
		Tokens:      tokens,
	}
}

// selectRecent preserves the most recent items verbatim.
func (dc *DeterministicCompactor) selectRecent(items []ContextItem) []ContextItem {
	if len(items) <= dc.RecentItemCount {
		return items
	}
	// Return the last N items (most recent).
	return items[len(items)-dc.RecentItemCount:]
}

// truncateWithEllipsis shortens text to maxLen, adding "..." if truncated.
func truncateWithEllipsis(text string, maxLen int) string {
	if len(text) <= maxLen {
		return text
	}
	if maxLen <= 3 {
		return text[:maxLen]
	}
	return text[:maxLen-3] + "..."
}

// estimateTokens provides a rough token estimate for a summary string.
func estimateTokens(text string) int {
	if text == "" {
		return 0
	}
	// Simple heuristic: ~4 chars per token.
	return (len(text) + 3) / 4
}

// ClassifyItem categorizes a context item based on content heuristics.
// Order matters: more specific patterns (TODO:, FIXME:) are checked before
// broader ones (implement, fix) to avoid misclassification.
func ClassifyItem(content string) ItemCategory {
	lower := strings.ToLower(content)

	// Decision indicators.
	if strings.Contains(lower, "adr-") ||
		strings.Contains(lower, "architectural decision") ||
		strings.Contains(lower, "invariant") ||
		strings.Contains(lower, "decision:") ||
		strings.Contains(lower, "must not") ||
		strings.Contains(lower, "must be") {
		return CategoryDecision
	}

	// Completed task indicators.
	if strings.Contains(lower, "completed") ||
		strings.Contains(lower, "merged") ||
		strings.Contains(lower, "task done") ||
		strings.Contains(lower, "✓") ||
		strings.Contains(lower, "lineage/run") {
		return CategoryTaskCompleted
	}

	// Blocker indicators (checked before user request to catch TODO:/FIXME:).
	if strings.Contains(lower, "blocked") ||
		strings.Contains(lower, "error:") ||
		strings.Contains(lower, "failed") ||
		strings.Contains(lower, "todo:") ||
		strings.Contains(lower, "fixme:") {
		return CategoryBlocker
	}

	// System indicators.
	if strings.Contains(lower, "system:") ||
		strings.Contains(lower, "you are a") ||
		strings.Contains(lower, "role mandate") {
		return CategorySystem
	}

	// User request indicators.
	if strings.Contains(lower, "user:") ||
		strings.Contains(lower, "please") ||
		strings.Contains(lower, "implement") ||
		strings.Contains(lower, "fix") {
		return CategoryUserRequest
	}

	return CategoryOther
}
