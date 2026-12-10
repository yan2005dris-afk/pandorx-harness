package sqlite

import (
	"context"
	"reflect"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/knowledge"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/relations"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/search"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// TestSearchFreeBatchRelationsEquivalence verifies that batch-loaded relations
// produce the same IDs, SupersededBy, and RelatedRecords as the per-candidate
// path for a realistic fixture with multiple candidates, incoming/outgoing
// relations, and supersedes edges.
func TestSearchFreeBatchRelationsEquivalence(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	knowledgeDB, err := platsqlite.Open(dir+"/knowledge.db", platsqlite.ScopeKnowledge)
	if err != nil {
		t.Fatalf("open knowledge db: %v", err)
	}
	t.Cleanup(func() { _ = knowledgeDB.Close() })

	ks := NewKnowledgeStoreSQLite(knowledgeDB, nil)

	// Seed 5 knowledge items with overlapping content.
	items := []struct {
		query string
		title string
	}{
		{"old cache advice", "Old Cache Advice"},
		{"modern wal config", "Modern WAL Config"},
		{"journal mode guide", "Journal Mode Guide"},
		{"checkpoint tuning", "Checkpoint Tuning"},
		{"busy timeout fix", "Busy Timeout Fix"},
	}
	for _, item := range items {
		if _, err := ks.PutFinding(ctx, project.CommunityFinding{
			Query:     item.query,
			Title:     item.title,
			Problem:   "sqlite cache contention and journal mode",
			Solution:  item.title + " solution for sqlite performance",
			SourceURL: "https://example.com/" + item.query,
			Community: "agent",
			Score:     10,
		}); err != nil {
			t.Fatalf("PutFinding %s: %v", item.query, err)
		}
	}

	// Create relations:
	// - "modern wal config" supersedes "old cache advice"
	// - "checkpoint tuning" related_to "busy timeout fix"
	// - "journal mode guide" related_to "old cache advice"
	relRepo := NewRelationRepositorySQLite(nil, knowledgeDB)
	relSvc := relations.NewService(relRepo)

	cases := []struct {
		source string
		target string
		typ    relations.RelationType
	}{
		{"gotcha:modern wal config", "gotcha:old cache advice", relations.RelationSupersedes},
		{"gotcha:checkpoint tuning", "gotcha:busy timeout fix", relations.RelationRelatedTo},
		{"gotcha:journal mode guide", "gotcha:old cache advice", relations.RelationRelatedTo},
	}
	for _, c := range cases {
		if _, err := relSvc.Create(ctx, relations.Relation{
			Source:     relations.Reference{Scope: relations.ScopeKnowledge, Kind: relations.KindKnowledgeItem, ID: c.source},
			Type:       c.typ,
			Target:     relations.Reference{Scope: relations.ScopeKnowledge, Kind: relations.KindKnowledgeItem, ID: c.target},
			Provenance: relations.ProvenanceUser,
		}); err != nil {
			t.Fatalf("Create relation %s -> %s: %v", c.source, c.target, err)
		}
	}
	if _, err := relSvc.Create(ctx, relations.Relation{
		Source:     relations.Reference{Scope: relations.ScopeKnowledge, Kind: relations.KindKnowledgeItem, ID: "gotcha:old cache advice"},
		Type:       relations.RelationRelatedTo,
		Target:     relations.Reference{Scope: relations.ScopeExternal, Kind: relations.KindGitHubIssue, ID: "owner/repo#315"},
		Provenance: relations.ProvenanceUser,
	}); err != nil {
		t.Fatalf("create external relation: %v", err)
	}

	// Run SearchFree with a query that matches all 5 items.
	results, err := ks.SearchFree(ctx, "sqlite cache contention", 10)
	if err != nil {
		t.Fatalf("SearchFree: %v", err)
	}
	if len(results) < 5 {
		t.Fatalf("expected at least 5 results, got %d", len(results))
	}

	// Build lookup maps.
	byID := make(map[string]knowledge.SearchResult)
	for _, r := range results {
		byID[r.ID] = r
	}

	// S2: Verify supersedes is detected.
	old, ok := byID["gotcha:old cache advice"]
	if !ok {
		t.Fatal("old cache advice not in results")
	}
	if old.SupersededBy != "gotcha:modern wal config" {
		t.Errorf("old cache advice SupersededBy = %q, want %q", old.SupersededBy, "gotcha:modern wal config")
	}

	// S2: Verify related records are present.
	checkpoint, ok := byID["gotcha:checkpoint tuning"]
	if !ok {
		t.Fatal("checkpoint tuning not in results")
	}
	if len(checkpoint.RelatedRecords) == 0 {
		t.Error("checkpoint tuning should have related records")
	}

	journal, ok := byID["gotcha:journal mode guide"]
	if !ok {
		t.Fatal("journal mode guide not in results")
	}
	if len(journal.RelatedRecords) == 0 {
		t.Error("journal mode guide should have related records")
	}

	// S2: Verify the superseded item is ranked lower.
	var oldIdx, modernIdx int
	for i, r := range results {
		if r.ID == "gotcha:old cache advice" {
			oldIdx = i
		}
		if r.ID == "gotcha:modern wal config" {
			modernIdx = i
		}
	}
	if oldIdx < modernIdx {
		t.Errorf("superseded item ranked higher: old at %d, modern at %d", oldIdx, modernIdx)
	}

	// S3: Compare batch enrichment against per-candidate enrichment on the same
	// document set to verify equivalence.
	rows, err := knowledgeDB.QueryContext(ctx, `
SELECT k.id, k.kind, k.source_url, k.payload, k.updated_at
FROM knowledge_items k
JOIN knowledge_items_fts f ON f.id = k.id
WHERE k.kind IN ('gotcha', 'doc', 'practice') AND knowledge_items_fts MATCH ?
ORDER BY bm25(knowledge_items_fts)
LIMIT 50`, "sqlite cache contention")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	docs, _, err := collectKnowledgeDocs(rows)
	if err != nil {
		t.Fatalf("collectKnowledgeDocs: %v", err)
	}

	// Clone docs for per-candidate path.
	perCandidate := make([]search.Document, len(docs))
	copy(perCandidate, docs)
	for i := range perCandidate {
		enrichDocumentRelations(ctx, relRepo, &perCandidate[i], relations.Reference{
			Scope: relations.ScopeKnowledge,
			Kind:  relations.KindKnowledgeItem,
			ID:    perCandidate[i].ID,
		})
	}

	// Clone docs for batch path.
	batchDocs := make([]search.Document, len(docs))
	for i, d := range docs {
		batchDocs[i] = search.Document{
			ID:        d.ID,
			Source:    d.Source,
			Category:  d.Category,
			Title:     d.Title,
			Content:   d.Content,
			CreatedAt: d.CreatedAt,
		}
	}
	enrichKnowledgeRelations(ctx, relRepo, batchDocs)

	// Compare per document.
	for i := range docs {
		pc := perCandidate[i]
		b := batchDocs[i]

		if pc.SupersededBy != b.SupersededBy {
			t.Errorf("%s: SupersededBy mismatch: per-candidate=%q batch=%q", pc.ID, pc.SupersededBy, b.SupersededBy)
		}

		if !reflect.DeepEqual(pc.RelatedRecords, b.RelatedRecords) {
			t.Errorf("%s: related records differ in content or order: per-candidate=%+v batch=%+v",
				pc.ID, pc.RelatedRecords, b.RelatedRecords)
		}
	}
}
