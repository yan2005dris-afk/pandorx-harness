package knowledge

import (
	"fmt"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/memory"
)

// CommunityFinding is one synthesized finding from the community (StackOverflow,
// Reddit): a problem someone hit, how it was solved, and where the answer
// came from. It is cached locally so the same question never costs a second
// web round-trip.
type CommunityFinding struct {
	// Query is the question the finding answers, as the user wrote it.
	Query string `json:"query" yaml:"query"`

	// Title is the headline of the source thread.
	Title string `json:"title" yaml:"title"`

	// Problem is the synthesized statement of the problem.
	Problem string `json:"problem" yaml:"problem"`

	// Solution is the synthesized solution, HTML noise already stripped.
	Solution string `json:"solution" yaml:"solution"`

	// SourceURL is the provenance of the finding; a finding without it is
	// an opinion, not evidence.
	SourceURL string `json:"source_url" yaml:"source_url"`

	// Community names where it came from ("StackOverflow", "Reddit").
	Community string `json:"community" yaml:"community"`

	// Score is the popularity of the source thread, used to pick the best
	// finding when several answers exist.
	Score int `json:"score" yaml:"score"`

	// CachedAt is when the finding was synthesized and stored.
	CachedAt time.Time `json:"cached_at" yaml:"cached_at"`

	// Vector is the embedding of Title+Content, filled by explicit
	// reindexing. Empty means not indexed yet: search stays on BM25.
	Vector []float32 `json:"vector,omitempty" yaml:"vector,omitempty"`
}

// Validate reports whether the finding is well formed: it must answer a
// question, come from a named community, and cite its source.
func (f CommunityFinding) Validate() error {
	if strings.TrimSpace(f.Query) == "" {
		return fmt.Errorf("community finding: query is required")
	}
	if strings.TrimSpace(f.Community) == "" {
		return fmt.Errorf("community finding: community is required")
	}
	if strings.TrimSpace(f.SourceURL) == "" {
		return fmt.Errorf("community finding: source url is required")
	}
	return nil
}

// NormalizeKnowledgeQuery returns the canonical key of a knowledge query:
// lowercased, trimmed, with internal whitespace collapsed. Two queries that
// differ only in case or spacing are the same question and must resolve to
// the same cache entry. The implementation lives in memory, which knowledge
// already depends on.
func NormalizeKnowledgeQuery(query string) string {
	return memory.NormalizeKnowledgeQuery(query)
}
