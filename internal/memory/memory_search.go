package memory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const DefaultCandidateLimit = 50

// QueryDocumentSource returns a bounded set of documents for a query. The
// project-memory adapter uses FTS5; secondary sources use query-aware SQL.
type QueryDocumentSource interface {
	CollectSearchCandidates(ctx context.Context, query string, limit int) ([]Document, error)
}

// MemorySearchService is the shared query path used by the CLI and automatic
// context retrieval. It collects bounded results from every source and ranks
// them using the current Engine.
type MemorySearchService struct {
	engine         *Engine
	candidateLimit int
}

func NewMemorySearchService() *MemorySearchService {
	return &MemorySearchService{engine: NewEngine(), candidateLimit: DefaultCandidateLimit}
}

// Search queries all sources with the same query and bound. Source failures are
// returned alongside any partial results so callers can preserve their existing
// error policy.
func (s *MemorySearchService) Search(ctx context.Context, query string, filter Filter, sources ...QueryDocumentSource) ([]SearchHit, error) {
	if s == nil || s.engine == nil {
		return nil, errors.New("memory search: service is not initialized")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(sources) == 0 {
		return nil, nil
	}

	var docs []Document
	var sourceErrors []error
	for index, source := range sources {
		if source == nil {
			continue
		}
		items, err := source.CollectSearchCandidates(ctx, query, s.candidateLimit)
		if err != nil {
			sourceErrors = append(sourceErrors, fmt.Errorf("collect search candidates from source %d: %w", index, err))
			continue
		}
		docs = append(docs, items...)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.engine.Search(ctx, docs, query, filter), errors.Join(sourceErrors...)
}

// QueryTerms returns bounded, normalized alphanumeric tokens for query-aware
// secondary sources that do not have an FTS index.
func QueryTerms(query string) []string {
	const maxTerms = 12
	var terms []string
	seen := make(map[string]struct{})
	var current strings.Builder
	flush := func() {
		term := current.String()
		current.Reset()
		if utf8.RuneCountInString(term) < 2 || len(terms) >= maxTerms {
			return
		}
		if _, ok := seen[term]; ok {
			return
		}
		seen[term] = struct{}{}
		terms = append(terms, term)
	}
	for _, r := range strings.ToLower(query) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			current.WriteRune(r)
		} else {
			flush()
			if len(terms) >= maxTerms {
				break
			}
		}
	}
	if len(terms) < maxTerms {
		flush()
	}
	return terms
}

// LikeContainsPattern escapes SQLite LIKE metacharacters in a query token.
func LikeContainsPattern(term string) string {
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(term)
	return "%" + escaped + "%"
}
