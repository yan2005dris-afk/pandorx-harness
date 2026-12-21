package knowledge

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

type knowledgeFakeDocStore struct {
	docs map[string]TechDoc
}

func newFakeDocStore(initial ...TechDoc) *knowledgeFakeDocStore {
	s := &knowledgeFakeDocStore{docs: make(map[string]TechDoc, len(initial))}
	for _, d := range initial {
		s.docs[d.LibraryID] = d
	}
	return s
}

func (f *knowledgeFakeDocStore) GetDoc(_ context.Context, libraryID string) (*TechDoc, error) {
	d, ok := f.docs[libraryID]
	if !ok {
		return nil, nil
	}
	cp := d
	return &cp, nil
}

func (f *knowledgeFakeDocStore) PutDoc(_ context.Context, doc TechDoc) error {
	f.docs[doc.LibraryID] = doc
	return nil
}

func (f *knowledgeFakeDocStore) ListDocs(_ context.Context) ([]TechDocRef, error) {
	refs := make([]TechDocRef, 0, len(f.docs))
	for _, d := range f.docs {
		refs = append(refs, d.Ref())
	}
	return refs, nil
}

type knowledgeFakeDocProvider struct {
	failOn map[string]error
	calls  []string
}

func (p *knowledgeFakeDocProvider) ResolveAndFetch(_ context.Context, techName string) (*TechDoc, error) {
	p.calls = append(p.calls, techName)
	if err, ok := p.failOn[techName]; ok {
		return nil, err
	}
	return &TechDoc{
		LibraryID:  "/docs/" + techName,
		Technology: techName,
		Content:    fmt.Sprintf("# %s documentation\nOfficial reference.", techName),
		CachedAt:   time.Now().UTC(),
	}, nil
}

func TestSeeder_Seed(t *testing.T) {
	existingGo := TechDoc{
		LibraryID:  "/docs/go",
		Technology: "go",
		Content:    "# Go cached",
		CachedAt:   time.Now().UTC(),
	}

	tests := []struct {
		name        string
		initial     []TechDoc
		failOn      map[string]error
		req         SeedRequest
		wantSeeded  int
		wantSkipped int
		wantFailed  int
		wantCalls   int
	}{
		{
			name:        "full default seed",
			req:         SeedRequest{},
			wantSeeded:  len(DefaultSeedTopics()),
			wantSkipped: 0,
			wantFailed:  0,
			wantCalls:   len(DefaultSeedTopics()),
		},
		{
			name: "partial failure fail-soft on 429 and network error",
			failOn: map[string]error{
				"react":  errors.New("context7 resolve: status 429 for \"react\""),
				"docker": errors.New("context7 query: dial tcp: connection refused"),
			},
			req:         SeedRequest{Topics: []string{"go", "react", "python", "docker"}},
			wantSeeded:  2,
			wantSkipped: 0,
			wantFailed:  2,
			wantCalls:   4,
		},
		{
			name:        "skip existing without force",
			initial:     []TechDoc{existingGo},
			req:         SeedRequest{Topics: []string{"go", "python"}, Force: false},
			wantSeeded:  1,
			wantSkipped: 1,
			wantFailed:  0,
			wantCalls:   1,
		},
		{
			name:        "re-fetch existing with force",
			initial:     []TechDoc{existingGo},
			req:         SeedRequest{Topics: []string{"go", "python"}, Force: true},
			wantSeeded:  2,
			wantSkipped: 0,
			wantFailed:  0,
			wantCalls:   2,
		},
		{
			name:        "deduplicates and trims topics",
			req:         SeedRequest{Topics: []string{" go ", "go", "", "  sqlite"}},
			wantSeeded:  2,
			wantSkipped: 0,
			wantFailed:  0,
			wantCalls:   2,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeDocStore(tc.initial...)
			provider := &knowledgeFakeDocProvider{failOn: tc.failOn}
			seeder := NewSeeder(store, provider)

			res, err := seeder.Seed(context.Background(), tc.req)
			if err != nil {
				t.Fatalf("Seed() unexpected error: %v", err)
			}
			if len(res.Seeded) != tc.wantSeeded {
				t.Errorf("Seeded = %v (len %d), want len %d", res.Seeded, len(res.Seeded), tc.wantSeeded)
			}
			if len(res.Skipped) != tc.wantSkipped {
				t.Errorf("Skipped = %v (len %d), want len %d", res.Skipped, len(res.Skipped), tc.wantSkipped)
			}
			if len(res.Failed) != tc.wantFailed {
				t.Errorf("Failed = %v (len %d), want len %d", res.Failed, len(res.Failed), tc.wantFailed)
			}
			if len(res.Warnings) != tc.wantFailed {
				t.Errorf("Warnings = %v (len %d), want len %d", res.Warnings, len(res.Warnings), tc.wantFailed)
			}
			if len(provider.calls) != tc.wantCalls {
				t.Errorf("provider calls = %v (len %d), want len %d", provider.calls, len(provider.calls), tc.wantCalls)
			}
		})
	}
}
