package knowledge

import (
	"context"
	"strings"
	"testing"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

type memoryMirrorSourceFake struct {
	decisions []project.Decision
}

func (s memoryMirrorSourceFake) ListDecisions(context.Context) ([]project.Decision, error) {
	return append([]project.Decision(nil), s.decisions...), nil
}

func (s memoryMirrorSourceFake) ListStages(context.Context) ([]project.Decision, error) {
	var stages []project.Decision
	for _, decision := range s.decisions {
		if decision.Stage != "" {
			stages = append(stages, decision)
		}
	}
	return stages, nil
}

func (memoryMirrorSourceFake) GetState(context.Context) (*project.ProjectState, error) {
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
	service := NewMemoryMirrorService(memoryMirrorSourceFake{decisions: []project.Decision{
		{ID: "z-rule", Category: project.CategoryConvention, Title: "Z rule", Content: "second", State: project.MemoryStateApproved},
		{ID: "pending", Category: project.CategoryDecision, Title: "Pending", Content: "hidden proposal", State: project.MemoryStateProposed},
		{ID: "deprecated", Category: project.CategoryGotcha, Title: "Deprecated", Content: "hidden old rule", State: project.MemoryStateDeprecated},
		{ID: "rejected", Category: project.CategoryDecision, Title: "Rejected", Content: "hidden rejected", State: project.MemoryStateRejected},
		{ID: "needs-review", Category: project.CategoryConvention, Title: "Needs review", Content: "hidden migrated rule", State: project.MemoryStateApproved, NeedsReview: true},
		{ID: "a-rule", Category: project.CategoryConvention, Title: "A rule", Content: "first", State: project.MemoryStateApproved},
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
	service := NewMemoryMirrorService(memoryMirrorSourceFake{decisions: []project.Decision{
		{ID: "legacy", Category: project.CategoryDecision, Title: "Legacy decision", Content: "legacy content"},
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
	service := NewMemoryMirrorService(memoryMirrorSourceFake{decisions: []project.Decision{
		{ID: "stage", Stage: project.StageSystemNature, Category: project.CategoryDecision, Title: "Go", Content: "Go profile", State: project.MemoryStateApproved, Source: project.ProvenanceUser},
		{ID: "memory", Category: project.CategoryConvention, Title: "Formatting", Content: "Keep formatting stable", State: project.MemoryStateApproved},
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
