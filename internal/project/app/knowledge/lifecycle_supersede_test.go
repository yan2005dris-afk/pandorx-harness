package knowledge_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/knowledge"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func (s *lifecycleStoreFake) SupersedeDecisions(_ context.Context, previous, replacement *project.Decision) error {
	if s.putErr != nil {
		return s.putErr
	}
	s.supersedeCalls++
	s.decisions[previous.ID] = *previous
	s.decisions[replacement.ID] = *replacement
	return nil
}

func TestLifecycleSupersedeCreatesLinkedVersionsAtomically(t *testing.T) {
	old := memoryDecision("deployment-rule", project.MemoryStateApproved)
	store := newLifecycleStoreFake(old)
	service := knowledge.NewLifecycleService(store)
	input := knowledge.SupersedeInput{
		Reason: "new deployment contract supersedes the old one",
		Replacement: knowledge.RememberProjectInput{
			Category: "decision", Title: "New deployment rule", Content: "Use phased deploys.",
			SourceURL: "docs/deployment.md", Provenance: project.MemoryProvenanceRepositoryEvidence,
		},
	}
	got, err := service.Supersede(context.Background(), old.ID, input)
	if err != nil {
		t.Fatalf("Supersede: %v", err)
	}
	if got.Previous.State != project.MemoryStateSuperseded || got.Previous.SupersededBy != "deployment-rule-v2" {
		t.Fatalf("previous version = %#v", got.Previous)
	}
	if got.Replacement.ID != "deployment-rule-v2" || got.Replacement.Version != 2 || got.Replacement.State != project.MemoryStateProposed {
		t.Fatalf("replacement version = %#v", got.Replacement)
	}
	if !strings.Contains(got.Replacement.Justification, input.Reason) || got.Replacement.Provenance != project.MemoryProvenanceRepositoryEvidence {
		t.Fatalf("replacement did not retain reason/provenance: %#v", got.Replacement)
	}
	if store.supersedeCalls != 1 {
		t.Fatalf("atomic store calls = %d, want 1", store.supersedeCalls)
	}
	got, err = service.Supersede(context.Background(), "deployment-rule-v2", input)
	if err != nil || got.Replacement.ID != "deployment-rule-v3" || got.Replacement.Version != 3 {
		t.Fatalf("second supersede = %#v, err %v", got, err)
	}
}

func TestLifecycleSupersedeRejectsInvalidReplacementAndStoreFailure(t *testing.T) {
	old := memoryDecision("old", project.MemoryStateApproved)
	store := newLifecycleStoreFake(old)
	service := knowledge.NewLifecycleService(store)
	if _, err := service.Supersede(context.Background(), old.ID, knowledge.SupersedeInput{Reason: "replace"}); err == nil {
		t.Fatal("missing replacement must fail")
	}
	store.putErr = errors.New("transaction failed")
	_, err := service.Supersede(context.Background(), old.ID, knowledge.SupersedeInput{
		Reason: "replace", Replacement: knowledge.RememberProjectInput{Category: "decision", Title: "new", Content: "new content", SourceURL: "docs/new.md"},
	})
	if err == nil || !strings.Contains(err.Error(), "transaction failed") {
		t.Fatalf("Supersede error = %v", err)
	}
	if store.decisions[old.ID].State != project.MemoryStateApproved || len(store.decisions) != 1 {
		t.Fatalf("failed supersede changed rows: %#v", store.decisions)
	}
}

var _ knowledge.MemoryLifecycleStore = (*lifecycleStoreFake)(nil)
