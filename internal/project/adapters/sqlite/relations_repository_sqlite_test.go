package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/relations"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestRelationRepositoryPersistsAndFindsBothDirections(t *testing.T) {
	ctx := context.Background()
	projectDB, knowledgeDB := openRelationTestDBs(t)
	repo := projectsqlite.NewRelationRepositorySQLite(projectDB, knowledgeDB)
	source := relations.Reference{Scope: relations.ScopeProject, Kind: relations.KindDecision, ID: "decision-1"}
	target := relations.Reference{Scope: relations.ScopeProject, Kind: relations.KindPDDPlan, ID: "work-item"}
	if _, err := projectDB.Exec(`INSERT INTO project_decisions (id, category, title, payload, updated_at) VALUES ('decision-1', 'decision', 'Decision one', '{}', CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplacePDDIndex(ctx, []relations.RecordSummary{{Reference: target, Title: "The plan", Path: "pdd/active/work-item/plan.md", Status: "active"}}); err != nil {
		t.Fatalf("ReplacePDDIndex: %v", err)
	}
	link := relations.Relation{Source: source, Type: relations.RelationEvidencedBy, Target: target, Provenance: relations.ProvenanceUser}
	if err := repo.PutRelation(ctx, link); err != nil {
		t.Fatalf("PutRelation: %v", err)
	}

	for _, query := range []struct {
		ref       relations.Reference
		direction relations.Direction
	}{{source, relations.DirectionOutgoing}, {target, relations.DirectionIncoming}, {source, relations.DirectionBoth}} {
		found, err := repo.FindRelations(ctx, query.ref, query.direction, 10)
		if err != nil {
			t.Fatalf("FindRelations(%s): %v", query.direction, err)
		}
		if len(found) != 1 || found[0] != link {
			t.Errorf("FindRelations(%s, %s) = %+v, want persisted relation", query.ref.Key(), query.direction, found)
		}
	}
	resolved, found, err := repo.Resolve(ctx, target)
	if err != nil || !found || resolved.Path != "pdd/active/work-item/plan.md" {
		t.Fatalf("Resolve(PDD plan) = %+v, %t, %v", resolved, found, err)
	}
}

func TestProjectRelationsNeverWriteIntoGlobalKnowledgeDatabase(t *testing.T) {
	ctx := context.Background()
	projectDB, knowledgeDB := openRelationTestDBs(t)
	repo := projectsqlite.NewRelationRepositorySQLite(projectDB, knowledgeDB)
	source := relations.Reference{Scope: relations.ScopeProject, Kind: relations.KindDecision, ID: "decision-1"}
	target := relations.Reference{Scope: relations.ScopeKnowledge, Kind: relations.KindKnowledgeItem, ID: "knowledge-1"}
	if _, err := projectDB.Exec(`INSERT INTO project_decisions (id, category, title, payload, updated_at) VALUES ('decision-1', 'decision', 'Decision one', '{}', CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	if _, err := knowledgeDB.Exec(`INSERT INTO knowledge_topics (id, name, slug, category, created_at) VALUES ('topic', 'Go', 'go', 'language', CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	if _, err := knowledgeDB.Exec(`INSERT INTO knowledge_items (id, topic_id, kind, title, source_url, payload, created_at, updated_at) VALUES ('knowledge-1', 'topic', 'pattern', 'Global pattern', 'https://example.com', '{}', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	link := relations.Relation{Source: source, Type: relations.RelationRelatedTo, Target: target, Provenance: relations.ProvenanceAgent}
	if err := repo.PutRelation(ctx, link); err != nil {
		t.Fatalf("PutRelation: %v", err)
	}
	var projectRows, knowledgeRows int
	if err := projectDB.QueryRow("SELECT COUNT(*) FROM project_relations").Scan(&projectRows); err != nil {
		t.Fatal(err)
	}
	if err := knowledgeDB.QueryRow("SELECT COUNT(*) FROM knowledge_relations").Scan(&knowledgeRows); err != nil {
		t.Fatal(err)
	}
	if projectRows != 1 || knowledgeRows != 0 {
		t.Fatalf("relation rows project=%d knowledge=%d, want 1 and 0", projectRows, knowledgeRows)
	}
}

func TestPDDIndexRefreshMovesLocatorAndLeavesMissingRelationsVisible(t *testing.T) {
	ctx := context.Background()
	projectDB, knowledgeDB := openRelationTestDBs(t)
	repo := projectsqlite.NewRelationRepositorySQLite(projectDB, knowledgeDB)
	source := relations.Reference{Scope: relations.ScopeProject, Kind: relations.KindDecision, ID: "decision-1"}
	target := relations.Reference{Scope: relations.ScopeProject, Kind: relations.KindPDDPlan, ID: "work-item"}
	if _, err := projectDB.Exec(`INSERT INTO project_decisions (id, category, title, payload, updated_at) VALUES ('decision-1', 'decision', 'Decision one', '{}', CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplacePDDIndex(ctx, []relations.RecordSummary{{Reference: target, Title: "The plan", Path: "pdd/active/work-item/plan.md", Status: "active"}}); err != nil {
		t.Fatal(err)
	}
	link := relations.Relation{Source: source, Type: relations.RelationEvidencedBy, Target: target, Provenance: relations.ProvenanceUser}
	if err := repo.PutRelation(ctx, link); err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplacePDDIndex(ctx, []relations.RecordSummary{{Reference: target, Title: "The plan", Path: "pdd/archive/work-item/plan.md", Status: "archived"}}); err != nil {
		t.Fatal(err)
	}
	service := relations.NewService(repo)
	linked, err := service.Related(ctx, source, relations.DirectionOutgoing, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(linked) != 1 || linked[0].Record.Path != "pdd/archive/work-item/plan.md" || linked[0].Record.Status != "archived" {
		t.Fatalf("linked archived plan = %+v", linked)
	}
	if err := repo.ReplacePDDIndex(ctx, nil); err != nil {
		t.Fatal(err)
	}
	linked, err = service.Related(ctx, source, relations.DirectionOutgoing, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(linked) != 1 || linked[0].Record.Status != "missing" {
		t.Fatalf("removed linked target = %+v, want visible missing target", linked)
	}
}

func TestPDDIndexRefreshDoesNotRewriteUnchangedMetadata(t *testing.T) {
	ctx := context.Background()
	projectDB, knowledgeDB := openRelationTestDBs(t)
	repo := projectsqlite.NewRelationRepositorySQLite(projectDB, knowledgeDB)
	ref := relations.Reference{Scope: relations.ScopeProject, Kind: relations.KindPDDPlan, ID: "work-item"}
	record := relations.RecordSummary{Reference: ref, Title: "The plan", Path: "pdd/active/work-item/plan.md", Status: "active"}
	if err := repo.ReplacePDDIndex(ctx, []relations.RecordSummary{record}); err != nil {
		t.Fatal(err)
	}
	var before string
	if err := projectDB.QueryRow("SELECT updated_at FROM project_record_index WHERE kind=? AND id=?", string(ref.Kind), ref.ID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplacePDDIndex(ctx, []relations.RecordSummary{record}); err != nil {
		t.Fatal(err)
	}
	var after string
	if err := projectDB.QueryRow("SELECT updated_at FROM project_record_index WHERE kind=? AND id=?", string(ref.Kind), ref.ID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("unchanged metadata updated_at changed from %q to %q", before, after)
	}
}

func openRelationTestDBs(t *testing.T) (*sqlite.DB, *sqlite.DB) {
	t.Helper()
	root := t.TempDir()
	projectDB, err := sqlite.Open(filepath.Join(root, "project.db"), sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open project db: %v", err)
	}
	knowledgeDB, err := sqlite.Open(filepath.Join(root, "knowledge.db"), sqlite.ScopeKnowledge)
	if err != nil {
		_ = projectDB.Close()
		t.Fatalf("open knowledge db: %v", err)
	}
	t.Cleanup(func() {
		_ = knowledgeDB.Close()
		_ = projectDB.Close()
	})
	return projectDB, knowledgeDB
}
