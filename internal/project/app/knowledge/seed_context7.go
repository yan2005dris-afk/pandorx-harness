package knowledge

import (
	"context"
	"fmt"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/doccache"
)

// DefaultSeedTopics returns the curated list of core technologies for seeding
// the global knowledge base from Context7 (no hardcoded versions).
func DefaultSeedTopics() []string {
	return []string{
		"go",
		"typescript",
		"angular",
		"react",
		"nextjs",
		"python",
		"docker",
		"sqlite",
	}
}

// SeedRequest configures a knowledge seeding run.
type SeedRequest struct {
	// Topics overrides the curated default list when non-empty.
	Topics []string
	// Force re-fetches topics even if they already exist in the global knowledge DB.
	Force bool
}

// SeedFailure records a single topic that failed to seed without aborting the run.
type SeedFailure struct {
	Topic   string `json:"topic"`
	Warning string `json:"warning"`
}

// SeedResult summarizes the outcome of a knowledge seeding run.
type SeedResult struct {
	Seeded   []string      `json:"seeded"`
	Skipped  []string      `json:"skipped"`
	Failed   []SeedFailure `json:"failed,omitempty"`
	Warnings []string      `json:"warnings,omitempty"`
}

// Seeder populates the global knowledge store with documentation fetched from
// an external DocProvider (such as Context7).
type Seeder struct {
	docs *doccache.Service
}

// NewSeeder wires a Seeder to a DocStore and DocProvider.
func NewSeeder(store doccache.DocStore, provider doccache.DocProvider) *Seeder {
	return &Seeder{docs: doccache.NewService(store, provider)}
}

// Seed fetches and persists documentation sequentially for the requested topics
// (or DefaultSeedTopics when req.Topics is empty). Failures on individual topics
// are recorded in Failed/Warnings without aborting the remaining topics.
func (s *Seeder) Seed(ctx context.Context, req SeedRequest) (SeedResult, error) {
	if err := ctx.Err(); err != nil {
		return SeedResult{}, err
	}
	if s == nil || s.docs == nil {
		return SeedResult{}, fmt.Errorf("knowledge seed: seeder is not configured")
	}

	topics := normalizeSeedTopics(req.Topics)
	if len(topics) == 0 {
		topics = DefaultSeedTopics()
	}

	syncResults, err := s.docs.SyncTechnologies(ctx, topics, req.Force)
	if err != nil {
		return SeedResult{}, fmt.Errorf("knowledge seed: %w", err)
	}

	out := SeedResult{
		Seeded:  []string{},
		Skipped: []string{},
	}
	for _, r := range syncResults {
		switch {
		case r.Fetched:
			out.Seeded = append(out.Seeded, r.Technology)
		case r.Hit:
			out.Skipped = append(out.Skipped, r.Technology)
		default:
			w := strings.TrimSpace(r.Warning)
			if w == "" {
				w = "unknown error"
			}
			out.Failed = append(out.Failed, SeedFailure{
				Topic:   r.Technology,
				Warning: w,
			})
			out.Warnings = append(out.Warnings, fmt.Sprintf("%s: %s", r.Technology, w))
		}
	}
	return out, nil
}

func normalizeSeedTopics(topics []string) []string {
	seen := make(map[string]bool, len(topics))
	out := make([]string, 0, len(topics))
	for _, raw := range topics {
		t := strings.TrimSpace(raw)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}
