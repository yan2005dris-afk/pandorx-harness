package sqlite_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/relations"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// fakeEmbedder is deterministic: synonyms share a dimension, so paraphrases
// score on cosine even with no shared tokens. No network, no key.
type fakeEmbedder struct {
	dims int
}

func (f *fakeEmbedder) Embed(_ context.Context, text string) ([]float32, error) {
	vec := make([]float32, f.dims)
	for _, tok := range fakeTokens(text) {
		dim := fakeConcept(tok)
		if dim >= 0 && dim < f.dims {
			vec[dim]++
		}
	}
	return vec, nil
}

func fakeTokens(text string) []string {
	var out []string
	var cur strings.Builder
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else if cur.Len() > 1 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	if cur.Len() > 1 {
		out = append(out, cur.String())
	}
	return out
}

func fakeConcept(tok string) int {
	switch tok {
	case "cancel", "cancellation", "abort", "terminate", "stop":
		return 0
	case "context", "operation", "task", "work", "request":
		return 1
	case "go", "golang", "language", "runtime":
		return 2
	case "mutex", "lock", "synchronization", "sync":
		return 3
	case "deadlock", "hang", "blocked", "leak", "leakage":
		return 4
	case "channel", "pipe", "queue", "buffer":
		return 5
	case "sqlite", "database", "storage", "db":
		return 6
	case "fix", "solve", "repair", "resolve":
		return 7
	default:
		return -1
	}
}

func setupTestDBs(t *testing.T) (*projectsqlite.ProjectRepositorySQLite, *projectsqlite.KnowledgeStoreSQLite) {
	t.Helper()
	dir := t.TempDir()
	knowledgeDB, err := sqlite.Open(filepath.Join(dir, "knowledge.db"), sqlite.ScopeKnowledge)
	if err != nil {
		t.Fatalf("open knowledge db: %v", err)
	}
	projectDB, err := sqlite.Open(filepath.Join(dir, "project.db"), sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open project db: %v", err)
	}
	t.Cleanup(func() {
		_ = knowledgeDB.Close()
		_ = projectDB.Close()
	})

	ks := projectsqlite.NewKnowledgeStoreSQLite(knowledgeDB, projectDB)
	return projectsqlite.NewProjectRepositorySQLite(projectDB), ks
}

func TestUnifiedKnowledgeItemsStoresAndRelations(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	knowledgeDB, err := sqlite.Open(filepath.Join(dir, "knowledge.db"), sqlite.ScopeKnowledge)
	if err != nil {
		t.Fatalf("open knowledge db: %v", err)
	}
	projectDB, err := sqlite.Open(filepath.Join(dir, "project.db"), sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open project db: %v", err)
	}
	t.Cleanup(func() {
		_ = knowledgeDB.Close()
		_ = projectDB.Close()
	})

	docStore := projectsqlite.NewDocStoreSQLite(knowledgeDB)
	commStore := projectsqlite.NewCommunityStoreSQLite(knowledgeDB)
	ks := projectsqlite.NewKnowledgeStoreSQLite(knowledgeDB, projectDB)

	doc := project.TechDoc{
		LibraryID:  "/golang/go",
		Technology: "Go",
		Version:    "1.27",
		Content:    "Context cancellation stops goroutines cleanly.",
		CachedAt:   time.Now().UTC(),
	}
	if err := docStore.PutDoc(ctx, doc); err != nil {
		t.Fatalf("PutDoc: %v", err)
	}
	gotDoc, err := docStore.GetDoc(ctx, "/golang/go")
	if err != nil || gotDoc == nil || gotDoc.Content != doc.Content {
		t.Fatalf("GetDoc = %+v, err=%v", gotDoc, err)
	}
	refs, err := docStore.ListDocs(ctx)
	if err != nil || len(refs) != 1 || refs[0].LibraryID != "/golang/go" {
		t.Fatalf("ListDocs = %+v, err=%v", refs, err)
	}

	low := project.CommunityFinding{
		Query:     "SQLite busy timeout",
		Title:     "Low score answer",
		Problem:   "database is locked",
		Solution:  "increase timeout",
		SourceURL: "https://stackoverflow.com/q/1",
		Community: "StackOverflow",
		Score:     5,
	}
	high := project.CommunityFinding{
		Query:     "  sqlite   busy timeout ",
		Title:     "High score answer",
		Problem:   "database is locked",
		Solution:  "enable WAL and PRAGMA busy_timeout = 5000",
		SourceURL: "https://stackoverflow.com/q/2",
		Community: "StackOverflow",
		Score:     50,
	}
	if err := commStore.PutFinding(ctx, high); err != nil {
		t.Fatalf("PutFinding high: %v", err)
	}
	if err := commStore.PutFinding(ctx, low); err != nil {
		t.Fatalf("PutFinding low: %v", err)
	}
	gotFinding, err := commStore.GetFinding(ctx, "sqlite busy timeout")
	if err != nil || gotFinding == nil || gotFinding.Score != 50 {
		t.Fatalf("GetFinding = %+v, err=%v (expected higher score 50 kept)", gotFinding, err)
	}

	// KnowledgeStoreSQLite.PutFinding overwrites and reports updated flag.
	updated, err := ks.PutFinding(ctx, project.CommunityFinding{
		Query:     "sqlite busy timeout",
		Title:     "Updated answer",
		Problem:   "database is locked",
		Solution:  "use WAL mode and busy_timeout",
		SourceURL: "https://stackoverflow.com/q/3",
		Community: "agent",
		Score:     100,
	})
	if err != nil || !updated {
		t.Fatalf("KnowledgeStore.PutFinding updated=%t, err=%v", updated, err)
	}

	// Both doc and gotcha live in knowledge_items.
	var itemCount int
	if err := knowledgeDB.QueryRow("SELECT COUNT(*) FROM knowledge_items;").Scan(&itemCount); err != nil {
		t.Fatalf("count knowledge_items: %v", err)
	}
	if itemCount != 2 {
		t.Fatalf("expected 2 rows in knowledge_items, got %d", itemCount)
	}

	// ReindexKnowledge is now a no-op since vector embeddings have been removed.
	reindexed, err := ks.ReindexKnowledge(ctx)
	if err != nil {
		t.Fatalf("ReindexKnowledge: %v", err)
	}
	if reindexed.Indexed != 0 {
		t.Fatalf("ReindexKnowledge.Indexed = %d, want 0 (no-op)", reindexed.Indexed)
	}

	// SearchFree finds both docs and gotchas from knowledge_items.
	matches, err := ks.SearchFree(ctx, "cancel context operation", 5)
	if err != nil || len(matches) == 0 || matches[0].ID != "doc:/golang/go" {
		t.Fatalf("SearchFree = %+v, err=%v", matches, err)
	}

	// ADR 0025 relations resolve both doc:<libID> and gotcha:<query> in knowledge_items.
	relRepo := projectsqlite.NewRelationRepositorySQLite(projectDB, knowledgeDB)
	relSvc := relations.NewService(relRepo)
	if _, err := ks.PutDecision(ctx, project.Decision{
		Schema:        project.SchemaDecision,
		ID:            "use-wal",
		Category:      project.CategoryDecision,
		Title:         "Use WAL mode",
		Content:       "Enable WAL and busy_timeout",
		Justification: "Concurrency",
		Source:        project.ProvenanceUser,
	}); err != nil {
		t.Fatalf("PutDecision: %v", err)
	}

	for _, targetID := range []string{"doc:/golang/go", "gotcha:sqlite busy timeout", "sqlite busy timeout"} {
		rel, err := relSvc.Create(ctx, relations.Relation{
			Source:     relations.Reference{Scope: relations.ScopeProject, Kind: relations.KindDecision, ID: "use-wal"},
			Type:       relations.RelationRelatedTo,
			Target:     relations.Reference{Scope: relations.ScopeKnowledge, Kind: relations.KindKnowledgeItem, ID: targetID},
			Provenance: relations.ProvenanceAgent,
		})
		if err != nil {
			t.Fatalf("Create relation to %q failed: %v", targetID, err)
		}
		if rel.Target.ID != targetID {
			t.Fatalf("unexpected target id: %q", rel.Target.ID)
		}
	}
}

func TestFTS5PreFilteringAndOperatorSanitization(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	knowledgeDB, err := sqlite.Open(filepath.Join(dir, "knowledge.db"), sqlite.ScopeKnowledge)
	if err != nil {
		t.Fatalf("open knowledge db: %v", err)
	}
	projectDB, err := sqlite.Open(filepath.Join(dir, "project.db"), sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open project db: %v", err)
	}
	t.Cleanup(func() {
		_ = knowledgeDB.Close()
		_ = projectDB.Close()
	})

	ks := projectsqlite.NewKnowledgeStoreSQLite(knowledgeDB, projectDB)

	if _, err := ks.PutFinding(ctx, project.CommunityFinding{
		Query:     "fts5 special syntax",
		Title:     "FTS5 Tokenization Guide",
		Problem:   "raw colons and asterisks break match",
		Solution:  "quote tokens safely before sqlite fts5 match",
		SourceURL: "https://sqlite.org/fts5.html",
		Community: "agent",
		Score:     10,
	}); err != nil {
		t.Fatalf("PutFinding: %v", err)
	}

	// Query contains FTS5 special operators (*, :, (), -) that must be sanitized.
	matches, err := ks.SearchFree(ctx, `title:fts5* (match) -broken`, 5)
	if err != nil {
		t.Fatalf("SearchFree with FTS5 operators failed: %v", err)
	}
	if len(matches) != 1 || matches[0].ID != "gotcha:fts5 special syntax" {
		t.Fatalf("SearchFree FTS5 = %+v, want 1 match", matches)
	}

	if _, err := ks.PutDecision(ctx, project.Decision{
		Schema:        project.SchemaDecision,
		ID:            "use-fts5",
		Category:      project.CategoryDecision,
		Title:         "Adopt SQLite FTS5",
		Content:       "Use virtual fts5 tables for lexical prefiltering.",
		Justification: "Performance",
		Source:        project.ProvenanceUser,
	}); err != nil {
		t.Fatalf("PutDecision: %v", err)
	}

	src := projectsqlite.NewSearchSource(projectDB)
	decMatches, err := src.CollectMatchingDecisions(ctx, "lexical:prefiltering*", 10)
	if err != nil {
		t.Fatalf("CollectMatchingDecisions: %v", err)
	}
	if len(decMatches) != 1 || decMatches[0].ID != "use-fts5" {
		t.Fatalf("CollectMatchingDecisions = %+v, want use-fts5", decMatches)
	}
}

func TestSearchFreeAppliesKnowledgeSupersedesRelations(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	knowledgeDB, err := sqlite.Open(filepath.Join(dir, "knowledge.db"), sqlite.ScopeKnowledge)
	if err != nil {
		t.Fatalf("open knowledge db: %v", err)
	}
	t.Cleanup(func() { _ = knowledgeDB.Close() })

	ks := projectsqlite.NewKnowledgeStoreSQLite(knowledgeDB, nil)

	if _, err := ks.PutFinding(ctx, project.CommunityFinding{
		Query:     "old sqlite cache advice",
		Title:     "Old SQLite Cache Advice",
		Problem:   "sqlite cache contention",
		Solution:  "use sqlite cache workaround",
		SourceURL: "https://example.com/old",
		Community: "agent",
		Score:     10,
	}); err != nil {
		t.Fatalf("PutFinding old: %v", err)
	}
	if _, err := ks.PutFinding(ctx, project.CommunityFinding{
		Query:     "modern sqlite wal config",
		Title:     "Modern SQLite WAL Config",
		Problem:   "sqlite cache contention",
		Solution:  "enable WAL and busy_timeout",
		SourceURL: "https://example.com/new",
		Community: "agent",
		Score:     50,
	}); err != nil {
		t.Fatalf("PutFinding new: %v", err)
	}

	relRepo := projectsqlite.NewRelationRepositorySQLite(nil, knowledgeDB)
	relSvc := relations.NewService(relRepo)
	if _, err := relSvc.Create(ctx, relations.Relation{
		Source:     relations.Reference{Scope: relations.ScopeKnowledge, Kind: relations.KindKnowledgeItem, ID: "gotcha:modern sqlite wal config"},
		Type:       relations.RelationSupersedes,
		Target:     relations.Reference{Scope: relations.ScopeKnowledge, Kind: relations.KindKnowledgeItem, ID: "gotcha:old sqlite cache advice"},
		Provenance: relations.ProvenanceUser,
	}); err != nil {
		t.Fatalf("Create knowledge supersedes: %v", err)
	}

	matches, err := ks.SearchFree(ctx, "sqlite cache contention", 5)
	if err != nil {
		t.Fatalf("SearchFree: %v", err)
	}
	if len(matches) < 2 {
		t.Fatalf("expected 2 matches, got %+v", matches)
	}
	if matches[0].ID != "gotcha:modern sqlite wal config" {
		t.Fatalf("expected modern item ranked first, got %+v", matches)
	}
	if matches[1].ID != "gotcha:old sqlite cache advice" || matches[1].SupersededBy != "gotcha:modern sqlite wal config" {
		t.Fatalf("expected old item marked superseded, got %+v", matches[1])
	}
}
