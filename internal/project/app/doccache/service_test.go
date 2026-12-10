package doccache

import (
	"context"
	"testing"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// fakeDocStore is the hand-rolled store the tests use.
type fakeDocStore struct {
	docs map[string]project.TechDoc
	err  error
}

func (f *fakeDocStore) GetDoc(_ context.Context, libraryID string) (*project.TechDoc, error) {
	if f.err != nil {
		return nil, f.err
	}
	if d, ok := f.docs[libraryID]; ok {
		copy := d
		return &copy, nil
	}
	return nil, nil
}

func (f *fakeDocStore) PutDoc(_ context.Context, doc project.TechDoc) error {
	if f.err != nil {
		return f.err
	}
	if f.docs == nil {
		f.docs = map[string]project.TechDoc{}
	}
	doc.ComputeHash()
	f.docs[doc.LibraryID] = doc
	return nil
}

func (f *fakeDocStore) ListDocs(_ context.Context) ([]project.TechDocRef, error) {
	if f.err != nil {
		return nil, f.err
	}
	var out []project.TechDocRef
	for _, d := range f.docs {
		out = append(out, d.Ref())
	}
	return out, nil
}

// fakeDocProvider records how often the provider was touched.
type fakeDocProvider struct {
	calls int
	err   error
}

func (f *fakeDocProvider) ResolveAndFetch(_ context.Context, techName string) (*project.TechDoc, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return &project.TechDoc{
		LibraryID:  "/" + techName,
		Technology: techName,
		Version:    "v1",
		Content:    "# " + techName + " docs",
	}, nil
}

// TestSyncCacheHitDoesNotCallProvider pins WU2 the acceptance rule: a cached
// technology never spends Context7 quota.
func TestSyncCacheHitDoesNotCallProvider(t *testing.T) {
	store := &fakeDocStore{docs: map[string]project.TechDoc{
		"/bbolt": {LibraryID: "/bbolt", Technology: "bbolt", Content: "cached"},
	}}
	provider := &fakeDocProvider{}
	svc := NewService(store, provider)

	results, err := svc.SyncTechnologies(context.Background(), []string{"bbolt"}, false)
	if err != nil {
		t.Fatalf("SyncTechnologies: %v", err)
	}
	if len(results) != 1 || !results[0].Hit {
		t.Fatalf("results = %+v, want one hit", results)
	}
	if provider.calls != 0 {
		t.Fatalf("provider called %d times on a cache hit, want 0", provider.calls)
	}
}

// TestSyncCacheMissFetchesAndPersists pins the miss path: fetch and store.
func TestSyncCacheMissFetchesAndPersists(t *testing.T) {
	store := &fakeDocStore{}
	provider := &fakeDocProvider{}
	svc := NewService(store, provider)

	results, err := svc.SyncTechnologies(context.Background(), []string{"cobra"}, false)
	if err != nil {
		t.Fatalf("SyncTechnologies: %v", err)
	}
	if len(results) != 1 || !results[0].Fetched || results[0].LibraryID != "/cobra" {
		t.Fatalf("results = %+v, want one fetch of /cobra", results)
	}
	if provider.calls != 1 {
		t.Fatalf("provider called %d times, want 1", provider.calls)
	}
	got, _ := store.GetDoc(context.Background(), "/cobra")
	if got == nil || got.Content != "# cobra docs" {
		t.Fatalf("stored doc = %+v", got)
	}
}

// TestSyncForceRefetchesEvenOnHit pins force=true bypassing the cache.
func TestSyncForceRefetchesEvenOnHit(t *testing.T) {
	store := &fakeDocStore{docs: map[string]project.TechDoc{
		"/x": {LibraryID: "/x", Technology: "x", Content: "old"},
	}}
	provider := &fakeDocProvider{}
	svc := NewService(store, provider)

	results, err := svc.SyncTechnologies(context.Background(), []string{"x"}, true)
	if err != nil {
		t.Fatalf("SyncTechnologies: %v", err)
	}
	if len(results) != 1 || !results[0].Fetched {
		t.Fatalf("results = %+v, want one fetch", results)
	}
	if provider.calls != 1 {
		t.Fatalf("provider called %d times on force, want 1", provider.calls)
	}
}

// TestSyncProviderFailureIsNonFatal pins fail-soft per technology.
func TestSyncProviderFailureIsNonFatal(t *testing.T) {
	store := &fakeDocStore{}
	provider := &fakeDocProvider{err: context.DeadlineExceeded}
	svc := NewService(store, provider)

	results, err := svc.SyncTechnologies(context.Background(), []string{"a", "b"}, false)
	if err != nil {
		t.Fatalf("SyncTechnologies: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("results = %+v, want 2 (one per technology)", results)
	}
	for _, r := range results {
		if r.Warning == "" {
			t.Fatalf("result %+v carries no warning", r)
		}
	}
}

// TestSyncDeduplicatesInput pins deterministic dedup (first wins).
func TestSyncDeduplicatesInput(t *testing.T) {
	store := &fakeDocStore{}
	provider := &fakeDocProvider{}
	svc := NewService(store, provider)

	results, err := svc.SyncTechnologies(context.Background(), []string{"x", "x", " x "}, false)
	if err != nil {
		t.Fatalf("SyncTechnologies: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("results = %+v, want 1 after dedup", results)
	}
}

// TestGetTechContextComposesMarkdown pins the prompt block shape.
func TestGetTechContextComposesMarkdown(t *testing.T) {
	store := &fakeDocStore{docs: map[string]project.TechDoc{
		"/bbolt": {LibraryID: "/bbolt", Technology: "bbolt", Version: "v1", Content: "# bbolt\ndocs"},
	}}
	svc := NewService(store, nil)

	text, err := svc.GetTechContext(context.Background(), []string{"bbolt"})
	if err != nil {
		t.Fatalf("GetTechContext: %v", err)
	}
	for _, want := range []string{"## Documentation (Local Cache): bbolt", "Version: v1", "# bbolt"} {
		if !contains(text, want) {
			t.Fatalf("context missing %q:\n%s", want, text)
		}
	}
	// Unknown technologies produce nothing, not an error.
	text, err = svc.GetTechContext(context.Background(), []string{"unknown"})
	if err != nil {
		t.Fatalf("GetTechContext unknown: %v", err)
	}
	if text != "" {
		t.Fatalf("unknown tech produced %q, want empty", text)
	}
}

// TestTechsForQueryMatchesBySubstring pins the query→techs match used by the
// composite retriever: a cached technology is picked when the prompt mentions
// it, case-insensitively.
func TestTechsForQueryMatchesBySubstring(t *testing.T) {
	store := &fakeDocStore{docs: map[string]project.TechDoc{
		"/bbolt":  {LibraryID: "/bbolt", Technology: "bbolt", Content: "c"},
		"/cobra":  {LibraryID: "/cobra", Technology: "cobra", Content: "c"},
		"/unused": {LibraryID: "/unused", Technology: "unused", Content: "c"},
	}}
	svc := NewService(store, nil)

	techs, err := svc.TechsForQuery(context.Background(), "Add a Cobra CLI using BBOLT")
	if err != nil {
		t.Fatalf("TechsForQuery: %v", err)
	}
	if len(techs) != 2 {
		t.Fatalf("techs = %v, want 2 (bbolt, cobra)", techs)
	}
}

func contains(s, substr string) bool {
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
