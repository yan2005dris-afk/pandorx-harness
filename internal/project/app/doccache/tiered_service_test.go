package doccache

import (
	"context"
	"strings"
	"testing"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// fakeCommunityStore is the hand-rolled gotcha cache the tests use.
type fakeCommunityStore struct {
	findings map[string]project.CommunityFinding
	err      error
}

func (f *fakeCommunityStore) GetFinding(_ context.Context, query string) (*project.CommunityFinding, error) {
	if f.err != nil {
		return nil, f.err
	}
	if got, ok := f.findings[project.NormalizeKnowledgeQuery(query)]; ok {
		copy := got
		return &copy, nil
	}
	return nil, nil
}

func (f *fakeCommunityStore) PutFinding(_ context.Context, finding project.CommunityFinding) error {
	if f.err != nil {
		return f.err
	}
	if f.findings == nil {
		f.findings = map[string]project.CommunityFinding{}
	}
	f.findings[project.NormalizeKnowledgeQuery(finding.Query)] = finding
	return nil
}

// fakeCommunityProvider records how often the web was searched.
type fakeCommunityProvider struct {
	calls    int
	findings []project.CommunityFinding
	err      error
}

func (f *fakeCommunityProvider) SearchCommunity(_ context.Context, _ string) ([]project.CommunityFinding, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.findings, nil
}

func soFinding(query string) project.CommunityFinding {
	return project.CommunityFinding{
		Query:     query,
		Title:     "bbolt Update returns ErrTimeout under load",
		Problem:   "concurrent Update calls time out",
		Solution:  "serialize writers behind a single goroutine",
		SourceURL: "https://stackoverflow.com/questions/1/bbolt",
		Community: "StackOverflow",
		Score:     42,
	}
}

// TestTieredDiagnosticMissPersistsThenSecondQueryIsOffline is the headline
// acceptance (criteria 1 and 2): the first diagnostic question pays the web,
// the second one is answered from .pandorx.db with zero provider calls.
func TestTieredDiagnosticMissPersistsThenSecondQueryIsOffline(t *testing.T) {
	community := &fakeCommunityStore{}
	provider := &fakeCommunityProvider{findings: []project.CommunityFinding{soFinding("")}}
	tiered := NewTieredService(nil, community, provider)
	ctx := context.Background()
	query := "panic while writing to bbolt"

	first := tiered.Retrieve(ctx, query, false)
	if first.Source != "COMMUNITY: StackOverflow" {
		t.Fatalf("first.Source = %q, want COMMUNITY: StackOverflow", first.Source)
	}
	if !strings.Contains(first.Content, "serialize writers") || !strings.Contains(first.Content, "stackoverflow.com") {
		t.Fatalf("first.Content = %q, want solution and provenance", first.Content)
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls = %d, want 1", provider.calls)
	}
	if len(community.findings) != 1 {
		t.Fatalf("finding not persisted: %+v", community.findings)
	}

	second := tiered.Retrieve(ctx, query, false)
	if second.Source != SourceLocal {
		t.Fatalf("second.Source = %q, want LOCAL CACHE", second.Source)
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls after second query = %d, want 1 (offline hit)", provider.calls)
	}
	if !strings.Contains(second.Content, "serialize writers") {
		t.Fatalf("second.Content = %q, want the cached finding", second.Content)
	}
}

// TestTieredReferenceMissFetchesContext7ThenLocalHit pins the second level:
// an uncached library in a reference question is fetched once, then served
// from the local cache.
func TestTieredReferenceMissFetchesContext7ThenLocalHit(t *testing.T) {
	store := &fakeDocStore{}
	docProvider := &fakeDocProvider{}
	docs := NewService(store, docProvider)
	tiered := NewTieredService(docs, &fakeCommunityStore{}, &fakeCommunityProvider{})
	ctx := context.Background()
	query := "how to use cobra subcommands"

	first := tiered.Retrieve(ctx, query, false)
	if first.Source != SourceContext7 {
		t.Fatalf("first.Source = %q, want CONTEXT7", first.Source)
	}
	if docProvider.calls != 1 {
		t.Fatalf("context7 calls = %d, want 1", docProvider.calls)
	}
	if !strings.Contains(first.Content, "cobra docs") {
		t.Fatalf("first.Content = %q, want the fetched docs", first.Content)
	}

	second := tiered.Retrieve(ctx, query, false)
	if second.Source != SourceLocal {
		t.Fatalf("second.Source = %q, want LOCAL CACHE", second.Source)
	}
	if docProvider.calls != 1 {
		t.Fatalf("context7 calls after second query = %d, want 1", docProvider.calls)
	}
}

// TestTieredOfflineDegradesWithoutPanic pins acceptance criterion 4: broken
// providers never panic and never block the local answer.
func TestTieredOfflineDegradesWithoutPanic(t *testing.T) {
	t.Run("nothing cached", func(t *testing.T) {
		docs := NewService(&fakeDocStore{}, &fakeDocProvider{err: context.DeadlineExceeded})
		community := &fakeCommunityStore{}
		provider := &fakeCommunityProvider{err: context.DeadlineExceeded}
		tiered := NewTieredService(docs, community, provider)

		result := tiered.Retrieve(context.Background(), "how to use cobra subcommands", false)
		if result.Source != SourceNone {
			t.Fatalf("Source = %q, want NONE", result.Source)
		}
		if result.Warning == "" {
			t.Fatal("offline run carries no warning")
		}
	})

	t.Run("cached gotcha still answers", func(t *testing.T) {
		community := &fakeCommunityStore{findings: map[string]project.CommunityFinding{}}
		query := "panic while writing to bbolt"
		community.findings[project.NormalizeKnowledgeQuery(query)] = soFinding(query)
		provider := &fakeCommunityProvider{err: context.DeadlineExceeded}
		tiered := NewTieredService(nil, community, provider)

		result := tiered.Retrieve(context.Background(), query, false)
		if result.Source != SourceLocal {
			t.Fatalf("Source = %q, want LOCAL CACHE despite offline providers", result.Source)
		}
		if provider.calls != 0 {
			t.Fatalf("provider calls = %d, want 0 on local hit", provider.calls)
		}
	})
}

// TestTieredForceWebSkipsLocalLevels pins --force-web semantics: the local
// answer is bypassed and the web is consulted again.
func TestTieredForceWebSkipsLocalLevels(t *testing.T) {
	query := "panic while writing to bbolt"
	community := &fakeCommunityStore{findings: map[string]project.CommunityFinding{}}
	community.findings[project.NormalizeKnowledgeQuery(query)] = soFinding(query)
	provider := &fakeCommunityProvider{findings: []project.CommunityFinding{soFinding(query)}}
	tiered := NewTieredService(nil, community, provider)

	result := tiered.Retrieve(context.Background(), query, true)
	if result.Source != "COMMUNITY: StackOverflow" {
		t.Fatalf("Source = %q, want the forced community answer", result.Source)
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls = %d, want 1", provider.calls)
	}
}

// TestTieredEmptyAndNilPaths pin the degenerate inputs: no query, no levels.
func TestTieredEmptyAndNilPaths(t *testing.T) {
	tiered := NewTieredService(nil, nil, nil)
	if result := tiered.Retrieve(context.Background(), "   ", false); result.Source != SourceNone {
		t.Fatalf("empty query Source = %q, want NONE", result.Source)
	}
	if result := tiered.Retrieve(context.Background(), "panic somewhere", false); result.Source != SourceNone {
		t.Fatalf("nil levels Source = %q, want NONE", result.Source)
	}
}

// TestLooksDiagnostic pins the query classifier: failures are diagnostic,
// API references are not.
func TestLooksDiagnostic(t *testing.T) {
	diagnostic := []string{
		"panic while writing",
		"db.Update returns an error",
		"goroutine deadlock in writer",
		"compile error after upgrade",
	}
	reference := []string{
		"how to use cobra subcommands",
		"bbolt bucket API reference",
		"structuring ports and adapters",
	}
	for _, q := range diagnostic {
		if !looksDiagnostic(q) {
			t.Fatalf("%q: expected diagnostic", q)
		}
	}
	for _, q := range reference {
		if looksDiagnostic(q) {
			t.Fatalf("%q: expected reference", q)
		}
	}
}

// TestRenderFinding pins the markdown block: heading, problem, solution and
// provenance line.
func TestRenderFinding(t *testing.T) {
	block := renderFinding(soFinding("q"))
	for _, want := range []string{
		"### bbolt Update returns ErrTimeout under load",
		"**Problem:** concurrent Update calls time out",
		"**Solution:** serialize writers behind a single goroutine",
		"**Source:** [StackOverflow] https://stackoverflow.com/questions/1/bbolt (score 42)",
	} {
		if !strings.Contains(block, want) {
			t.Fatalf("block missing %q:\n%s", want, block)
		}
	}
}
