package doccache

import (
	"context"
	"fmt"
	"strings"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// SyncResult reports the outcome of syncing one technology.
type SyncResult struct {
	Technology string
	LibraryID  string
	Hit        bool
	Fetched    bool
	Warning    string
}

// Service is the use case that owns the cached documentation.
// Store persists it, Provider fetches it; a nil Provider disables fetch.
type Service struct {
	store    DocStore
	provider DocProvider
}

// NewService wires the service to a store and a provider.
func NewService(store DocStore, provider DocProvider) *Service {
	return &Service{store: store, provider: provider}
}

// SyncTechnologies ensures every technology in techs is cached. Cache hits
// never touch the provider; misses fetch through DocProvider and persist.
// A failure for one technology is recorded as a Warning, never fatal.
func (s *Service) SyncTechnologies(ctx context.Context, techs []string, force bool) ([]SyncResult, error) {
	results := make([]SyncResult, 0, len(techs))
	seen := map[string]bool{}
	for _, tech := range techs {
		tech = strings.TrimSpace(tech)
		if tech == "" || seen[tech] {
			continue
		}
		seen[tech] = true

		if !force {
			if existing, err := s.store.ListDocs(ctx); err != nil {
				results = append(results, SyncResult{Technology: tech, Warning: "store failed"})
				continue
			} else {
				for _, ref := range existing {
					if ref.Technology == tech {
						results = append(results, SyncResult{Technology: tech, LibraryID: ref.LibraryID, Hit: true})
						break
					}
				}
				_ = existing
			}
		}

		// Check if already appended as hit.
		hit := false
		for _, r := range results {
			if r.Technology == tech && r.Hit {
				hit = true
				break
			}
		}
		if hit {
			continue
		}

		if s.provider == nil {
			results = append(results, SyncResult{Technology: tech, Warning: "no documentation provider configured"})
			continue
		}

		doc, err := s.provider.ResolveAndFetch(ctx, tech)
		if err != nil {
			results = append(results, SyncResult{Technology: tech, Warning: err.Error()})
			continue
		}
		if err := doc.Validate(); err != nil {
			results = append(results, SyncResult{Technology: tech, Warning: err.Error()})
			continue
		}
		if err := s.store.PutDoc(ctx, *doc); err != nil {
			results = append(results, SyncResult{Technology: tech, Warning: "persist: " + err.Error()})
			continue
		}
		results = append(results, SyncResult{Technology: tech, LibraryID: doc.LibraryID, Fetched: true})
	}
	return results, nil
}

// GetTechContext composes a Markdown block of cached documentation for techs,
// ready to be injected in the Planner or Implementer prompt.
func (s *Service) GetTechContext(ctx context.Context, techs []string) (string, error) {
	refs, err := s.store.ListDocs(ctx)
	if err != nil {
		return "", fmt.Errorf("doccache: list: %w", err)
	}
	byTech := map[string]project.TechDocRef{}
	for _, r := range refs {
		byTech[r.Technology] = r
	}

	var b strings.Builder
	for _, tech := range techs {
		ref, ok := byTech[strings.TrimSpace(tech)]
		if !ok {
			continue
		}
		doc, err := s.store.GetDoc(ctx, ref.LibraryID)
		if err != nil || doc == nil {
			continue
		}
		b.WriteString("\n## Documentation (Local Cache): " + doc.Technology + "\n\n")
		if doc.Version != "" {
			b.WriteString("Version: " + doc.Version + "\n\n")
		}
		b.WriteString(doc.Content)
		if !strings.HasSuffix(doc.Content, "\n") {
			b.WriteString("\n")
		}
	}
	return b.String(), nil
}

// TechsForQuery returns the cached technologies whose name appears in query,
// in index order with duplicates removed.
func (s *Service) TechsForQuery(ctx context.Context, query string) ([]string, error) {
	refs, err := s.store.ListDocs(ctx)
	if err != nil {
		return nil, fmt.Errorf("doccache: list: %w", err)
	}
	lower := strings.ToLower(query)
	seen := map[string]bool{}
	var out []string
	for _, ref := range refs {
		if ref.Technology == "" || seen[ref.Technology] {
			continue
		}
		if strings.Contains(lower, strings.ToLower(ref.Technology)) {
			seen[ref.Technology] = true
			out = append(out, ref.Technology)
		}
	}
	return out, nil
}
