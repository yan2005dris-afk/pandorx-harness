package runner

import (
	"context"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/knowledge"
	"github.com/yan2005dris-afk/pandorx/internal/memory"
)

// stubRAG is the minimal run_flow.ContextRetriever.
type stubRAG struct {
	text string
}

func (s *stubRAG) RetrieveContext(_ context.Context, _ string) (string, error) {
	return s.text, nil
}

// stubStore is an in-memory doccache.DocStore.
type stubStore struct {
	docs map[string]knowledge.TechDoc
}

func (s *stubStore) GetDoc(_ context.Context, libraryID string) (*knowledge.TechDoc, error) {
	if d, ok := s.docs[libraryID]; ok {
		copy := d
		return &copy, nil
	}
	return nil, nil
}

func (s *stubStore) PutDoc(_ context.Context, doc knowledge.TechDoc) error {
	if s.docs == nil {
		s.docs = map[string]knowledge.TechDoc{}
	}
	s.docs[doc.LibraryID] = doc
	return nil
}

func (s *stubStore) ListDocs(_ context.Context) ([]knowledge.TechDocRef, error) {
	var out []knowledge.TechDocRef
	for _, d := range s.docs {
		out = append(out, d.Ref())
	}
	return out, nil
}

func cachedBbolt() *knowledge.DocCacheService {
	store := &stubStore{docs: map[string]knowledge.TechDoc{
		"/bbolt": {LibraryID: "/bbolt", Technology: "bbolt", Version: "v1", Content: "# bbolt docs"},
	}}
	return knowledge.NewDocCacheService(store, nil)
}

// TestCompositeAppendsDocsMentionedInQuery pins WU4: the Planner prompt
// receives the cached doc when the query names the technology.
func TestCompositeAppendsDocsMentionedInQuery(t *testing.T) {
	retriever := NewCompositeContextRetriever(&stubRAG{text: "rag result"}, cachedBbolt())
	got, err := retriever.RetrieveContext(context.Background(), "use bbolt for storage")
	if err != nil {
		t.Fatalf("RetrieveContext: %v", err)
	}
	for _, want := range []string{"rag result", "## Documentation (Local Cache): bbolt"} {
		if !docretrieverContains(got, want) {
			t.Fatalf("got %q, want it to carry %q", got, want)
		}
	}
}

// TestCompositeWithoutDocsMatchReturnsOnlyRAG pins the no-match path.
func TestCompositeWithoutDocsMatchReturnsOnlyRAG(t *testing.T) {
	retriever := NewCompositeContextRetriever(&stubRAG{text: "rag result"}, cachedBbolt())
	got, err := retriever.RetrieveContext(context.Background(), "something unrelated")
	if err != nil {
		t.Fatalf("RetrieveContext: %v", err)
	}
	if got != "rag result" {
		t.Fatalf("got %q, want only rag result", got)
	}
}

// TestCompositeNilDocsServiceReturnsOnlyRAG pins the nil-service path.
func TestCompositeNilDocsServiceReturnsOnlyRAG(t *testing.T) {
	retriever := NewCompositeContextRetriever(&stubRAG{text: "rag result"}, nil)
	got, err := retriever.RetrieveContext(context.Background(), "bbolt")
	if err != nil {
		t.Fatalf("RetrieveContext: %v", err)
	}
	if got != "rag result" {
		t.Fatalf("got %q, want only rag result", got)
	}
}

// stubCommunityStore is the in-memory gotcha cache the tiered tests use.
type stubCommunityStore struct {
	findings map[string]knowledge.CommunityFinding
}

func (s *stubCommunityStore) GetFinding(_ context.Context, query string) (*knowledge.CommunityFinding, error) {
	if f, ok := s.findings[memory.NormalizeKnowledgeQuery(query)]; ok {
		copy := f
		return &copy, nil
	}
	return nil, nil
}

func (s *stubCommunityStore) PutFinding(_ context.Context, f knowledge.CommunityFinding) error {
	if s.findings == nil {
		s.findings = map[string]knowledge.CommunityFinding{}
	}
	s.findings[memory.NormalizeKnowledgeQuery(f.Query)] = f
	return nil
}

// TestCompositeTieredAppendsTheCachedGotcha pins S5: the runtime prompt
// carries the community finding that answers a diagnostic question, next to
// the RAG block.
func TestCompositeTieredAppendsTheCachedGotcha(t *testing.T) {
	query := "panic while writing to bbolt"
	community := &stubCommunityStore{findings: map[string]knowledge.CommunityFinding{
		memory.NormalizeKnowledgeQuery(query): {
			Query:     query,
			Title:     "bbolt writer panic",
			Solution:  "serialize writers behind a single goroutine",
			SourceURL: "https://stackoverflow.com/questions/1",
			Community: "StackOverflow",
			Score:     42,
		},
	}}
	tiered := knowledge.NewTieredService(nil, community, nil)
	retriever := NewCompositeContextRetriever(&stubRAG{text: "rag result"}, nil).WithTiered(tiered)

	got, err := retriever.RetrieveContext(context.Background(), query)
	if err != nil {
		t.Fatalf("RetrieveContext: %v", err)
	}
	for _, want := range []string{"rag result", "**Solution:** serialize writers behind a single goroutine", "stackoverflow.com"} {
		if !docretrieverContains(got, want) {
			t.Fatalf("got %q, want it to carry %q", got, want)
		}
	}
}

// TestCompositeTieredWithoutKnowledgeKeepsRAGOnly pins the quiet path: an
// unanswered question never blocks the RAG context.
func TestCompositeTieredWithoutKnowledgeKeepsRAGOnly(t *testing.T) {
	tiered := knowledge.NewTieredService(nil, &stubCommunityStore{}, nil)
	retriever := NewCompositeContextRetriever(&stubRAG{text: "rag result"}, nil).WithTiered(tiered)

	got, err := retriever.RetrieveContext(context.Background(), "panic somewhere with no cached answer")
	if err != nil {
		t.Fatalf("RetrieveContext: %v", err)
	}
	if got != "rag result" {
		t.Fatalf("got %q, want only rag result", got)
	}
}

func docretrieverContains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || indexOf(s, substr) >= 0)
}

func indexOf(s, substr string) int {
	for i := 0; i+len(substr) <= len(s); i++ {
		if s[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}

func TestKnowledgeCapTruncatesAtSectionBoundary(t *testing.T) {
	store := &stubStore{docs: map[string]knowledge.TechDoc{
		"/bbolt": {LibraryID: "/bbolt", Technology: "bbolt", Content: "### first finding\n\nshort\n\n### second finding\n\n" + string(make([]byte, 400))},
	}}
	retriever := NewCompositeContextRetriever(&stubRAG{text: "rag"}, knowledge.NewDocCacheService(store, nil)).WithKnowledgeBudget(40)
	got, usage, err := retriever.RetrieveContextWithUsage(context.Background(), "bbolt", 40)
	if err != nil {
		t.Fatalf("RetrieveContextWithUsage: %v", err)
	}
	if !usage.Truncated || usage.DroppedTokens == 0 || usage.Used > usage.Limit {
		t.Fatalf("usage = %+v", usage)
	}
	if !docretrieverContains(got, "first finding") || docretrieverContains(got, "second finding") || !docretrieverContains(got, "technical knowledge truncated") {
		t.Fatalf("not cut at the boundary with a marker: %q", got)
	}
}
