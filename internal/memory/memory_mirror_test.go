package memory

import (
	"context"
	"strings"
	"testing"
)

type memoryMirrorSourceFake struct {
	decisions []Decision
}

func (s memoryMirrorSourceFake) ListDecisions(context.Context) ([]Decision, error) {
	return append([]Decision(nil), s.decisions...), nil
}

func (s memoryMirrorSourceFake) ListStages(context.Context) ([]Decision, error) {
	var stages []Decision
	for _, decision := range s.decisions {
		if decision.Stage != "" {
			stages = append(stages, decision)
		}
	}
	return stages, nil
}

func (memoryMirrorSourceFake) GetState(context.Context) (*ProjectState, error) {
	return nil, nil
}

type memoryMirrorWriterFake struct {
	memories string
	agents   string
}

func (w *memoryMirrorWriterFake) WriteMemories(_, content string) error {
	w.memories = content
	return nil
}

func (w *memoryMirrorWriterFake) WriteAgentsBlock(_, content string) (bool, error) {
	w.agents = content
	return true, nil
}

func TestMemoryMirrorRegenerateIncludesOnlyApprovedReviewedMemoriesInStableOrder(t *testing.T) {
	writer := &memoryMirrorWriterFake{}
	service := NewMemoryMirrorService(memoryMirrorSourceFake{decisions: []Decision{
		{ID: "z-rule", Category: CategoryConvention, Title: "Z rule", Content: "second", State: MemoryStateApproved},
		{ID: "pending", Category: CategoryDecision, Title: "Pending", Content: "hidden proposal", State: MemoryStateProposed},
		{ID: "deprecated", Category: CategoryGotcha, Title: "Deprecated", Content: "hidden old rule", State: MemoryStateDeprecated},
		{ID: "rejected", Category: CategoryDecision, Title: "Rejected", Content: "hidden rejected", State: MemoryStateRejected},
		{ID: "needs-review", Category: CategoryConvention, Title: "Needs review", Content: "hidden migrated rule", State: MemoryStateApproved, NeedsReview: true},
		{ID: "a-rule", Category: CategoryConvention, Title: "A rule", Content: "first", State: MemoryStateApproved},
	}}, writer)

	if _, err := service.Regenerate(context.Background(), t.TempDir()); err != nil {
		t.Fatalf("Regenerate: %v", err)
	}
	for _, want := range []string{"A rule", "first", "Z rule", "second"} {
		if !strings.Contains(writer.memories, want) || !strings.Contains(writer.agents, want) {
			t.Errorf("generated views should contain %q; memories=%q agents=%q", want, writer.memories, writer.agents)
		}
	}
	for _, hidden := range []string{"Pending", "hidden proposal", "Deprecated", "hidden old rule", "Rejected", "Needs review"} {
		if strings.Contains(writer.memories, hidden) || strings.Contains(writer.agents, hidden) {
			t.Errorf("generated views should omit %q; memories=%q agents=%q", hidden, writer.memories, writer.agents)
		}
	}
	if strings.Index(writer.memories, "A rule") > strings.Index(writer.memories, "Z rule") {
		t.Fatalf("memory order is unstable: %q", writer.memories)
	}
}

func TestMemoryMirrorRegenerateTreatsLegacyEmptyStateAsApproved(t *testing.T) {
	writer := &memoryMirrorWriterFake{}
	service := NewMemoryMirrorService(memoryMirrorSourceFake{decisions: []Decision{
		{ID: "legacy", Category: CategoryDecision, Title: "Legacy decision", Content: "legacy content"},
	}}, writer)

	if _, err := service.Regenerate(context.Background(), t.TempDir()); err != nil {
		t.Fatalf("Regenerate: %v", err)
	}
	if !strings.Contains(writer.memories, "Legacy decision") || !strings.Contains(writer.agents, "Legacy decision") {
		t.Fatalf("legacy empty state should remain visible: memories=%q agents=%q", writer.memories, writer.agents)
	}
}

func TestMemoryMirrorPreservesApprovedWizardProfileInAgentsView(t *testing.T) {
	writer := &memoryMirrorWriterFake{}
	service := NewMemoryMirrorService(memoryMirrorSourceFake{decisions: []Decision{
		{ID: "stage", Stage: StageSystemNature, Category: CategoryDecision, Title: "Go", Content: "Go profile", State: MemoryStateApproved, Source: ProvenanceUser},
		{ID: "memory", Category: CategoryConvention, Title: "Formatting", Content: "Keep formatting stable", State: MemoryStateApproved},
	}}, writer)

	if _, err := service.Regenerate(context.Background(), t.TempDir()); err != nil {
		t.Fatalf("Regenerate: %v", err)
	}
	for _, want := range []string{"# Project profile", "Answer: Go", "Stated by the human", "Keep formatting stable"} {
		if !strings.Contains(writer.agents, want) {
			t.Errorf("managed AGENTS view lost profile content %q: %q", want, writer.agents)
		}
	}
}
