package compaction

import (
	"strings"
	"testing"
)

func TestDeterministicCompactor_Nil(t *testing.T) {
	var dc *DeterministicCompactor
	_, err := dc.Compact(nil)
	if err == nil {
		t.Error("expected error for nil compactor, got nil")
	} else if !strings.Contains(err.Error(), "Compactor is nil") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestDeterministicCompactor_EmptyItems(t *testing.T) {
	dc := NewDeterministicCompactor()
	result, err := dc.Compact(nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("result should not be nil")
	}
	if result.OriginalTokens != 0 {
		t.Errorf("OriginalTokens = %d, want 0", result.OriginalTokens)
	}
	if result.CompactedTokens != 0 {
		t.Errorf("CompactedTokens = %d, want 0", result.CompactedTokens)
	}
	if result.CompressionRatio != 1.0 {
		t.Errorf("CompressionRatio = %f, want 1.0", result.CompressionRatio)
	}
	if len(result.Decisions) != 0 {
		t.Errorf("Decisions = %d items, want 0", len(result.Decisions))
	}
	if len(result.CompletedTasks) != 0 {
		t.Errorf("CompletedTasks = %d items, want 0", len(result.CompletedTasks))
	}
	if len(result.Blockers) != 0 {
		t.Errorf("Blockers = %d items, want 0", len(result.Blockers))
	}
	if len(result.RecentItems) != 0 {
		t.Errorf("RecentItems = %d items, want 0", len(result.RecentItems))
	}
}

func TestDeterministicCompactor_DistillsDecisions(t *testing.T) {
	dc := NewDeterministicCompactor()
	items := []ContextItem{
		{
			ID:          "dec-1",
			Category:    CategoryDecision,
			Content:     "ADR-001: Use Go for all backend services. This is an invariant.",
			Tokens:      15,
			LineageHash: "hash-dec-1",
			FileRef:     "docs/decisions/001.md",
			Priority:    10,
		},
		{
			ID:          "dec-2",
			Category:    CategoryDecision,
			Content:     "ADR-002: All adapters must satisfy ports at compile time.",
			Tokens:      12,
			LineageHash: "hash-dec-2",
			FileRef:     "docs/decisions/002.md",
			Priority:    8,
		},
	}

	result, err := dc.Compact(items)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result.Decisions) == 0 {
		t.Error("expected at least 1 distilled decision")
	}

	// Check that lineage hashes are preserved.
	found := false
	for _, d := range result.Decisions {
		if d.LineageHash == "hash-dec-1" {
			found = true
			break
		}
	}
	if !found {
		t.Error("lineage hash not preserved in distilled decisions")
	}

	// Check that source IDs are preserved.
	var allIDs []string
	for _, d := range result.Decisions {
		allIDs = append(allIDs, d.SourceIDs...)
	}
	if !containsID(allIDs, "dec-1") || !containsID(allIDs, "dec-2") {
		t.Error("source IDs not preserved in distilled decisions")
	}
}

func TestDeterministicCompactor_DistillsCompletedTasks(t *testing.T) {
	dc := NewDeterministicCompactor()
	items := []ContextItem{
		{
			ID:          "task-1",
			Category:    CategoryTaskCompleted,
			Content:     "Task completed: implemented RAG chunking. lineage/run hash: abc123",
			Tokens:      20,
			LineageHash: "abc123",
			Priority:    5,
		},
		{
			ID:          "task-2",
			Category:    CategoryTaskCompleted,
			Content:     "Merged PR #42: added token counting.",
			Tokens:      10,
			LineageHash: "def456",
			Priority:    3,
		},
	}

	result, err := dc.Compact(items)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result.CompletedTasks) == 0 {
		t.Error("expected at least 1 distilled completed task")
	}

	// Verify lineage hashes preserved.
	var hashes []string
	for _, d := range result.CompletedTasks {
		if d.LineageHash != "" {
			hashes = append(hashes, d.LineageHash)
		}
	}
	if len(hashes) == 0 {
		t.Error("expected lineage hashes in completed tasks")
	}
}

func TestDeterministicCompactor_DistillsBlockers(t *testing.T) {
	dc := NewDeterministicCompactor()
	items := []ContextItem{
		{
			ID:       "blocker-1",
			Category: CategoryBlocker,
			Content:  "Blocked: waiting for API key. TODO: configure environment.",
			Tokens:   12,
			Priority: 7,
		},
	}

	result, err := dc.Compact(items)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result.Blockers) == 0 {
		t.Error("expected at least 1 distilled blocker")
	}

	if result.Blockers[0].Summary == "" {
		t.Error("blocker summary should not be empty")
	}
}

func TestDeterministicCompactor_PreservesRecentItems(t *testing.T) {
	dc := &DeterministicCompactor{
		RecentItemCount:  2,
		MaxSummaryLength: 500,
	}

	// Create 5 "other" items (not decisions, tasks, or blockers).
	items := make([]ContextItem, 5)
	for i := 0; i < 5; i++ {
		items[i] = ContextItem{
			ID:       "other-" + string(rune('0'+i)),
			Category: CategoryOther,
			Content:  "Conversation turn " + string(rune('0'+i)),
			Tokens:   5,
			Priority: 1,
		}
	}

	result, err := dc.Compact(items)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result.RecentItems) != 2 {
		t.Errorf("RecentItems = %d items, want 2", len(result.RecentItems))
	}

	// Should be the last 2 items.
	if len(result.RecentItems) >= 2 {
		if result.RecentItems[len(result.RecentItems)-2].ID != "other-3" {
			t.Errorf("expected recent item 'other-3', got %q", result.RecentItems[len(result.RecentItems)-2].ID)
		}
		if result.RecentItems[len(result.RecentItems)-1].ID != "other-4" {
			t.Errorf("expected recent item 'other-4', got %q", result.RecentItems[len(result.RecentItems)-1].ID)
		}
	}
}

func TestDeterministicCompactor_CompressionRatio(t *testing.T) {
	dc := NewDeterministicCompactor()

	// Create items with known token counts.
	items := []ContextItem{
		{
			ID:       "dec-1",
			Category: CategoryDecision,
			Content:  "This is a long decision text that will be distilled and compressed significantly.",
			Tokens:   100,
			Priority: 10,
		},
		{
			ID:       "task-1",
			Category: CategoryTaskCompleted,
			Content:  "Another long completed task description with many words.",
			Tokens:   80,
			Priority: 5,
		},
	}

	result, err := dc.Compact(items)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.OriginalTokens != 180 {
		t.Errorf("OriginalTokens = %d, want 180", result.OriginalTokens)
	}

	if result.CompressionRatio > 1.0 {
		t.Errorf("CompressionRatio = %f, should be <= 1.0", result.CompressionRatio)
	}

	if result.CompressionRatio <= 0 {
		t.Errorf("CompressionRatio = %f, should be > 0", result.CompressionRatio)
	}
}

func TestDeterministicCompactor_PriorityOrdering(t *testing.T) {
	dc := NewDeterministicCompactor()

	// Items with different priorities.
	items := []ContextItem{
		{
			ID:       "low",
			Category: CategoryDecision,
			Content:  "Low priority decision.",
			Tokens:   5,
			Priority: 1,
		},
		{
			ID:       "high",
			Category: CategoryDecision,
			Content:  "High priority decision.",
			Tokens:   5,
			Priority: 10,
		},
		{
			ID:       "medium",
			Category: CategoryDecision,
			Content:  "Medium priority decision.",
			Tokens:   5,
			Priority: 5,
		},
	}

	result, err := dc.Compact(items)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// The first source ID in the first distilled item should be "high" (highest priority).
	if len(result.Decisions) == 0 || len(result.Decisions[0].SourceIDs) == 0 {
		t.Fatal("expected at least 1 distilled decision with source IDs")
	}

	if result.Decisions[0].SourceIDs[0] != "high" {
		t.Errorf("first source ID = %q, want %q (highest priority first)", result.Decisions[0].SourceIDs[0], "high")
	}
}

func TestDeterministicCompactor_MixedCategories(t *testing.T) {
	dc := NewDeterministicCompactor()

	items := []ContextItem{
		{
			ID:          "dec-1",
			Category:    CategoryDecision,
			Content:     "ADR-001: Use hexagonal architecture.",
			Tokens:      10,
			LineageHash: "h1",
			Priority:    10,
		},
		{
			ID:          "task-1",
			Category:    CategoryTaskCompleted,
			Content:     "Completed: implemented embedding service.",
			Tokens:      10,
			LineageHash: "h2",
			Priority:    5,
		},
		{
			ID:       "blocker-1",
			Category: CategoryBlocker,
			Content:  "Blocked: need API credentials.",
			Tokens:   8,
			Priority: 7,
		},
		{
			ID:       "chat-1",
			Category: CategoryOther,
			Content:  "User: Can you help me with this?",
			Tokens:   6,
			Priority: 1,
		},
		{
			ID:       "chat-2",
			Category: CategoryOther,
			Content:  "Assistant: Sure, let me check the docs.",
			Tokens:   7,
			Priority: 1,
		},
	}

	result, err := dc.Compact(items)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result.Decisions) == 0 {
		t.Error("expected distilled decisions")
	}
	if len(result.CompletedTasks) == 0 {
		t.Error("expected distilled completed tasks")
	}
	if len(result.Blockers) == 0 {
		t.Error("expected distilled blockers")
	}
	if len(result.RecentItems) == 0 {
		t.Error("expected recent items")
	}

	// Total original tokens.
	if result.OriginalTokens != 41 {
		t.Errorf("OriginalTokens = %d, want 41", result.OriginalTokens)
	}
}

func TestDeterministicCompactor_Deterministic(t *testing.T) {
	dc := NewDeterministicCompactor()

	items := []ContextItem{
		{
			ID:          "dec-1",
			Category:    CategoryDecision,
			Content:     "ADR-001: Use Go for backend.",
			Tokens:      10,
			LineageHash: "hash1",
			Priority:    10,
		},
		{
			ID:          "task-1",
			Category:    CategoryTaskCompleted,
			Content:     "Completed: RAG engine.",
			Tokens:      8,
			LineageHash: "hash2",
			Priority:    5,
		},
		{
			ID:       "chat-1",
			Category: CategoryOther,
			Content:  "Hello world.",
			Tokens:   3,
			Priority: 1,
		},
	}

	// Run compaction multiple times and verify identical results.
	var firstResult *CompactedContext
	for i := 0; i < 5; i++ {
		result, err := dc.Compact(items)
		if err != nil {
			t.Fatalf("iteration %d: unexpected error: %v", i, err)
		}

		if i == 0 {
			firstResult = result
			continue
		}

		// Compare key fields.
		if result.OriginalTokens != firstResult.OriginalTokens {
			t.Errorf("iteration %d: OriginalTokens mismatch", i)
		}
		if result.CompactedTokens != firstResult.CompactedTokens {
			t.Errorf("iteration %d: CompactedTokens mismatch", i)
		}
		if len(result.Decisions) != len(firstResult.Decisions) {
			t.Errorf("iteration %d: Decisions count mismatch", i)
		}
	}
}

func TestDeterministicCompactor_SummaryTruncation(t *testing.T) {
	dc := &DeterministicCompactor{
		RecentItemCount:  5,
		MaxSummaryLength: 50,
	}

	longContent := strings.Repeat("A", 200)
	items := []ContextItem{
		{
			ID:       "long-1",
			Category: CategoryDecision,
			Content:  longContent,
			Tokens:   50,
			Priority: 10,
		},
	}

	result, err := dc.Compact(items)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result.Decisions) == 0 {
		t.Fatal("expected distilled decisions")
	}

	summary := result.Decisions[0].Summary
	if len(summary) > 50 {
		t.Errorf("summary length = %d, should be <= 50", len(summary))
	}

	if !strings.HasSuffix(summary, "...") {
		t.Error("truncated summary should end with '...'")
	}
}

// --- ClassifyItem tests ---

func TestClassifyItem(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    ItemCategory
	}{
		{
			name:    "ADR reference",
			content: "ADR-0016: Plan-Driven Development methodology.",
			want:    CategoryDecision,
		},
		{
			name:    "architectural decision",
			content: "Architectural decision: use hexagonal architecture.",
			want:    CategoryDecision,
		},
		{
			name:    "invariant",
			content: "This invariant must hold: all adapters satisfy ports.",
			want:    CategoryDecision,
		},
		{
			name:    "must not",
			content: "You must not modify docs/tesis files.",
			want:    CategoryDecision,
		},
		{
			name:    "completed task",
			content: "Task completed: implemented token counter.",
			want:    CategoryTaskCompleted,
		},
		{
			name:    "merged PR",
			content: "Merged PR #42: added embedding service.",
			want:    CategoryTaskCompleted,
		},
		{
			name:    "lineage run",
			content: "lineage/run: flow delegate:implementer succeeded.",
			want:    CategoryTaskCompleted,
		},
		{
			name:    "blocked",
			content: "Blocked: waiting for API key configuration.",
			want:    CategoryBlocker,
		},
		{
			name:    "error",
			content: "Error: connection refused at port 5432.",
			want:    CategoryBlocker,
		},
		{
			name:    "TODO",
			content: "TODO: implement the compaction service.",
			want:    CategoryBlocker,
		},
		{
			name:    "system prompt",
			content: "System: You are a helpful coding assistant.",
			want:    CategorySystem,
		},
		{
			name:    "user request",
			content: "User: Please implement the new feature.",
			want:    CategoryUserRequest,
		},
		{
			name:    "implement keyword",
			content: "Implement the FASE 4 context management.",
			want:    CategoryUserRequest,
		},
		{
			name:    "unknown category",
			content: "Just some random conversation text.",
			want:    CategoryOther,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ClassifyItem(tt.content)
			if got != tt.want {
				t.Errorf("ClassifyItem(%q) = %v, want %v", tt.content, got, tt.want)
			}
		})
	}
}

// --- Helper functions ---

func containsID(ids []string, id string) bool {
	for _, i := range ids {
		if i == id {
			return true
		}
	}
	return false
}

func TestTruncateWithEllipsis(t *testing.T) {
	tests := []struct {
		name   string
		text   string
		maxLen int
		want   string
	}{
		{
			name:   "no truncation needed",
			text:   "short",
			maxLen: 10,
			want:   "short",
		},
		{
			name:   "exact length",
			text:   "12345",
			maxLen: 5,
			want:   "12345",
		},
		{
			name:   "truncation with ellipsis",
			text:   "This is a longer text that needs truncation.",
			maxLen: 20,
			want:   "This is a longer ...",
		},
		{
			name:   "maxLen less than 3",
			text:   "Hello",
			maxLen: 2,
			want:   "He",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := truncateWithEllipsis(tt.text, tt.maxLen)
			if got != tt.want {
				t.Errorf("truncateWithEllipsis(%q, %d) = %q, want %q", tt.text, tt.maxLen, got, tt.want)
			}
		})
	}
}

func TestEstimateTokens(t *testing.T) {
	tests := []struct {
		name string
		text string
		want int
	}{
		{
			name: "empty",
			text: "",
			want: 0,
		},
		{
			name: "4 chars",
			text: "abcd",
			want: 1,
		},
		{
			name: "8 chars",
			text: "abcdefgh",
			want: 2,
		},
		{
			name: "100 chars",
			text: strings.Repeat("a", 100),
			want: 25,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := estimateTokens(tt.text)
			if got != tt.want {
				t.Errorf("estimateTokens(%q) = %d, want %d", tt.text, got, tt.want)
			}
		})
	}
}

func TestCompactorInterface(t *testing.T) {
	var _ Compactor = (*DeterministicCompactor)(nil)
}
