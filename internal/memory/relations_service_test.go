package memory

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestServiceCreatesOnlyRelationsWithResolvedLocalRecords(t *testing.T) {
	ctx := context.Background()
	projectRef := Reference{Scope: ScopeProject, Kind: KindDecision, ID: "architecture"}
	targetRef := Reference{Scope: ScopeProject, Kind: KindPDDTask, ID: "feature#T1"}
	repo := &memoryRepository{records: map[string]RecordSummary{
		projectRef.Key(): {Reference: projectRef, Title: "Architecture", Status: "derived"},
		targetRef.Key():  {Reference: targetRef, Title: "Define relations", Path: "pdd/tasks/feature.md", Status: "pending"},
	}}
	service := NewRelationsService(repo)

	created, err := service.Create(ctx, Relation{Source: projectRef, Type: RelationDecidedBy, Target: targetRef, Provenance: RelationsProvenanceAgent})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if len(repo.relations) != 1 || repo.relations[0] != created {
		t.Fatalf("persisted relations = %+v, created = %+v", repo.relations, created)
	}

	dangling := Relation{Source: projectRef, Type: RelationEvidencedBy, Target: Reference{Scope: ScopeProject, Kind: KindPDDPlan, ID: "missing"}, Provenance: RelationsProvenanceUser}
	if _, err := service.Create(ctx, dangling); err == nil {
		t.Fatal("Create() accepted a missing local target")
	}
	if len(repo.relations) != 1 {
		t.Fatalf("rejected relation changed persisted state: %+v", repo.relations)
	}
}

func TestServiceAllowsUnresolvedExternalTargetsAndReportsThem(t *testing.T) {
	ctx := context.Background()
	source := Reference{Scope: ScopeProject, Kind: KindDecision, ID: "architecture"}
	repo := &memoryRepository{records: map[string]RecordSummary{source.Key(): {Reference: source, Title: "Architecture"}}}
	service := NewRelationsService(repo)
	relation := Relation{
		Source: source, Type: RelationEvidencedBy,
		Target:     Reference{Scope: ScopeExternal, Kind: KindGitHubIssue, ID: "owner/repo#315"},
		Provenance: RelationsProvenanceUser,
	}
	if _, err := service.Create(ctx, relation); err != nil {
		t.Fatalf("Create(external) error = %v", err)
	}
	linked, err := service.Related(ctx, source, DirectionOutgoing, 5)
	if err != nil {
		t.Fatalf("Related() error = %v", err)
	}
	if len(linked) != 1 || linked[0].Record.Status != "unresolved" || linked[0].Record.Reference != relation.Target {
		t.Fatalf("Related() = %+v, want explicit unresolved external target", linked)
	}
}

func TestServiceBoundsDirectTraversal(t *testing.T) {
	ctx := context.Background()
	source := Reference{Scope: ScopeProject, Kind: KindDecision, ID: "architecture"}
	repo := &memoryRepository{records: map[string]RecordSummary{source.Key(): {Reference: source, Title: "Architecture"}}}
	service := NewRelationsService(repo)
	for i := 1; i <= 30; i++ {
		ref := Reference{Scope: ScopeExternal, Kind: KindGitHubIssue, ID: fmt.Sprintf("owner/repo#%d", i)}
		if _, err := service.Create(ctx, Relation{Source: source, Type: RelationRelatedTo, Target: ref, Provenance: RelationsProvenanceUser}); err != nil {
			t.Fatalf("Create(%s): %v", ref.ID, err)
		}
	}
	linked, err := service.Related(ctx, source, DirectionBoth, 999)
	if err != nil {
		t.Fatalf("Related() error = %v", err)
	}
	if len(linked) != MaxRelatedRecords {
		t.Fatalf("Related() returned %d records, want cap %d", len(linked), MaxRelatedRecords)
	}
}

func TestServiceSyncPDDRefreshesMetadataIndex(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "pdd", "tasks", "feature.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# Feature: Indexed\n\n## Tasks\n- [ ] T1: Parse metadata\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := &memoryRepository{records: make(map[string]RecordSummary)}
	service := NewRelationsService(repo)
	if err := service.SyncPDD(context.Background(), root); err != nil {
		t.Fatalf("SyncPDD() error = %v", err)
	}
	ref := Reference{Scope: ScopeProject, Kind: KindPDDTask, ID: "feature#T1"}
	if got, ok := repo.records[ref.Key()]; !ok || got.Title != "Parse metadata" {
		t.Fatalf("indexed task = %+v, found=%t", got, ok)
	}
}

func TestServiceRejectsKnowledgeToProjectRelationAndFindsSupersedes(t *testing.T) {
	ctx := context.Background()
	kRef := Reference{Scope: ScopeKnowledge, Kind: KindKnowledgeItem, ID: "gotcha:sqlite"}
	pRef := Reference{Scope: ScopeProject, Kind: KindDecision, ID: "adr-0007"}
	pNew := Reference{Scope: ScopeProject, Kind: KindDecision, ID: "adr-0022"}
	repo := &memoryRepository{records: map[string]RecordSummary{
		kRef.Key(): {Reference: kRef, Title: "SQLite WAL"},
		pRef.Key(): {Reference: pRef, Title: "Use bbolt"},
		pNew.Key(): {Reference: pNew, Title: "Use SQLite"},
	}}
	service := NewRelationsService(repo)

	if _, err := service.Create(ctx, Relation{
		Source: kRef, Type: RelationRelatedTo, Target: pRef, Provenance: RelationsProvenanceAgent,
	}); err == nil {
		t.Fatal("expected error when global knowledge points into project scope")
	}

	if _, err := service.Create(ctx, Relation{
		Source: pNew, Type: RelationSupersedes, Target: pRef, Provenance: RelationsProvenanceUser,
	}); err != nil {
		t.Fatalf("Create supersedes: %v", err)
	}
	linked, err := service.Related(ctx, pRef, DirectionIncoming, 5)
	if err != nil {
		t.Fatalf("Related: %v", err)
	}
	if len(linked) != 1 || linked[0].Relation.Type != RelationSupersedes || linked[0].Record.Reference != pNew {
		t.Fatalf("unexpected incoming supersedes: %+v", linked)
	}
}

type memoryRepository struct {
	records   map[string]RecordSummary
	relations []Relation
}

func (r *memoryRepository) ReplacePDDIndex(_ context.Context, records []RecordSummary) error {
	for _, record := range records {
		r.records[record.Reference.Key()] = record
	}
	return nil
}

func (r *memoryRepository) Resolve(_ context.Context, ref Reference) (RecordSummary, bool, error) {
	record, ok := r.records[ref.Key()]
	return record, ok, nil
}

func (r *memoryRepository) PutRelation(_ context.Context, relation Relation) error {
	r.relations = append(r.relations, relation)
	return nil
}

func (r *memoryRepository) FindRelations(_ context.Context, ref Reference, direction Direction, limit int) ([]Relation, error) {
	var found []Relation
	for _, relation := range r.relations {
		outgoing := relation.Source == ref
		incoming := relation.Target == ref
		if (direction == DirectionOutgoing && outgoing) || (direction == DirectionIncoming && incoming) || (direction == DirectionBoth && (outgoing || incoming)) {
			found = append(found, relation)
			if len(found) == limit {
				break
			}
		}
	}
	return found, nil
}
