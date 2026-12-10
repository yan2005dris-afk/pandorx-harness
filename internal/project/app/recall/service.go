// Package recall selects approved project memories for automatic context.
package recall

import (
	"context"
	"fmt"
	"sort"
	"strings"

	context_mgmt "github.com/yan2005dris-afk/pandorx/internal/context_mgmt/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/search"
)

const mmrLambda = 0.7

// MemorySearch is the shared lexical search port.
type MemorySearch interface {
	Search(context.Context, string, search.Filter, ...search.QueryDocumentSource) ([]search.Result, error)
}

// AccessRecorder records all used memory IDs in one transaction.
type AccessRecorder interface {
	RecordAccess(context.Context, []string) error
}

// Source supplies bounded FTS5 candidates to MemorySearch.
type Source interface {
	search.QueryDocumentSource
}

// Options limits which memory subset is considered. Empty fields use defaults.
type Options struct {
	Category string
	Limit    int
}

// Used identifies a recalled memory and its lexical ranking score.
type Used struct {
	ID    string  `json:"id"`
	Score float64 `json:"score"`
}

// Result is context ready for injection plus lineage-friendly recall metadata.
type Result struct {
	Context string `json:"context,omitempty"`
	Used    []Used `json:"used,omitempty"`
	Notice  string `json:"notice,omitempty"`
}

// Service composes search, deterministic diversification, and usage recording.
type Service struct {
	searcher MemorySearch
	sources  []search.QueryDocumentSource
	counter  *context_mgmt.HeuristicCounter
	recorder AccessRecorder
}

func NewService(searcher MemorySearch, source Source, recorder AccessRecorder) *Service {
	var sources []search.QueryDocumentSource
	if source != nil {
		sources = []search.QueryDocumentSource{source}
	}
	return &Service{searcher: searcher, sources: sources, counter: context_mgmt.NewHeuristicCounter(), recorder: recorder}
}

// Recall returns only approved memories that do not require migration review.
// Search errors are reported as Notice so context retrieval remains non-fatal.
func (s *Service) Recall(ctx context.Context, task string, budgetTokens int, opts Options) (Result, error) {
	if budgetTokens <= 0 {
		return Result{}, fmt.Errorf("recall: budget tokens must be positive")
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if s == nil || s.searcher == nil {
		return Result{Notice: "Project memory recall is unavailable: search service is not configured."}, nil
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 50
	}
	results, err := s.searcher.Search(ctx, task, search.Filter{Source: "memory", Category: opts.Category, Limit: limit}, s.sources...)
	if err != nil {
		return Result{Notice: "Project memory recall failed: " + err.Error()}, nil
	}
	candidates := make([]search.Result, 0, len(results))
	for _, item := range results {
		if item.Document.State == "approved" && !item.Document.NeedsReview && item.Document.ID != "" {
			candidates = append(candidates, item)
		}
	}
	// Search implementations normally return ranked results, but establish a
	// stable input order so equal MMR values always resolve by memory ID.
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Score == candidates[j].Score {
			return candidates[i].Document.ID < candidates[j].Document.ID
		}
		return candidates[i].Score > candidates[j].Score
	})

	selected := make([]search.Result, 0, min(limit, len(candidates)))
	remaining := append([]search.Result(nil), candidates...)
	usedTokens := 0
	for len(remaining) > 0 && len(selected) < limit {
		bestIndex, bestMMR := -1, -1.0
		for i, candidate := range remaining {
			redundancy := 0.0
			for _, chosen := range selected {
				if overlap := jaccard(candidate.Document, chosen.Document); overlap > redundancy {
					redundancy = overlap
				}
			}
			mmr := mmrLambda*candidate.Score - (1-mmrLambda)*redundancy
			if bestIndex < 0 || mmr > bestMMR || (mmr == bestMMR && candidate.Document.ID < remaining[bestIndex].Document.ID) {
				bestIndex, bestMMR = i, mmr
			}
		}
		candidate := remaining[bestIndex]
		remaining = append(remaining[:bestIndex], remaining[bestIndex+1:]...)
		chunk := formatDocument(candidate.Document)
		chunkTokens := s.counter.CountTokens(chunk)
		if usedTokens+chunkTokens > budgetTokens {
			continue
		}
		usedTokens += chunkTokens
		selected = append(selected, candidate)
	}

	var out Result
	var chunks []string
	for _, item := range selected {
		out.Used = append(out.Used, Used{ID: item.Document.ID, Score: item.Score})
		chunks = append(chunks, formatDocument(item.Document))
	}
	out.Context = strings.Join(chunks, "\n\n")
	return out, nil
}

// RecordUsed submits a deduplicated ID batch once; callers decide when a flow
// has consumed its context and should affect usage ranking.
func (s *Service) RecordUsed(ctx context.Context, used []Used) error {
	if s == nil || s.recorder == nil {
		return nil
	}
	seen := make(map[string]struct{}, len(used))
	ids := make([]string, 0, len(used))
	for _, item := range used {
		if item.ID == "" {
			continue
		}
		if _, exists := seen[item.ID]; exists {
			continue
		}
		seen[item.ID] = struct{}{}
		ids = append(ids, item.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	sort.Strings(ids)
	return s.recorder.RecordAccess(ctx, ids)
}

func formatDocument(doc search.Document) string {
	title := strings.TrimSpace(doc.Title)
	content := strings.TrimSpace(doc.Content)
	if title == "" {
		return content
	}
	if content == "" {
		return "## " + title
	}
	return "## " + title + "\n" + content
}

func jaccard(a, b search.Document) float64 {
	left, right := documentTerms(a), documentTerms(b)
	if len(left) == 0 && len(right) == 0 {
		return 0
	}
	intersection := 0
	for term := range left {
		if _, ok := right[term]; ok {
			intersection++
		}
	}
	return float64(intersection) / float64(len(left)+len(right)-intersection)
}

func documentTerms(doc search.Document) map[string]struct{} {
	terms := make(map[string]struct{})
	for _, value := range append([]string{doc.Title, doc.Content}, doc.Tags...) {
		for _, term := range strings.Fields(strings.ToLower(value)) {
			term = strings.Trim(term, ".,:;!?()[]{}\"'`#")
			if term != "" {
				terms[term] = struct{}{}
			}
		}
	}
	return terms
}
