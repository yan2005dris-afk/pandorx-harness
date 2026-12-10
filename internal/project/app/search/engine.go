package search

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/relations"
)

const (
	supersedesPenaltyFactor = 0.25
	maxRelatedPerResult     = 5
)

// Document is a searchable unit of project knowledge or execution history.
type Document struct {
	ID             string                   `json:"id"`
	Source         string                   `json:"source"`   // "memory" | "lineage"
	Category       string                   `json:"category"` // "decision" | "pattern" | "gotcha" | "run" | "step"
	Title          string                   `json:"title"`
	Content        string                   `json:"content"`
	Tags           []string                 `json:"tags,omitempty"`
	NeedsReview    bool                     `json:"needs_review,omitempty"`
	CreatedAt      time.Time                `json:"created_at"`
	State          string                   `json:"state,omitempty"`
	Importance     *float64                 `json:"importance,omitempty"`
	AccessCount    int                      `json:"access_count,omitempty"`
	LastAccessedAt *time.Time               `json:"last_accessed_at,omitempty"`
	FTSBM25        *float64                 `json:"-"`
	SupersededBy   string                   `json:"superseded_by,omitempty"`
	RelatedRecords []relations.LinkedRecord `json:"related_records,omitempty"`
}

// Result represents a scored match from the search engine.
type Result struct {
	Document       Document                 `json:"document"`
	Score          float64                  `json:"score"`
	Snippet        string                   `json:"snippet"`
	ScoreBreakdown ScoreBreakdown           `json:"score_breakdown"`
	SupersededBy   string                   `json:"superseded_by,omitempty"`
	RelatedRecords []relations.LinkedRecord `json:"related_records,omitempty"`
}

// ScoreBreakdown exposes the lexical score and available ranking factors.
// Metadata factors are omitted for worklogs and lineages that have no ranking
// metadata; project memories populate every factor.
type ScoreBreakdown struct {
	Relevance           float64  `json:"rel"`
	BaseScore           float64  `json:"base_score"`
	SupersedesFactor    float64  `json:"supersedes_factor"`
	PromotionAdjustment float64  `json:"promotion_adjustment"`
	Synthetic           bool     `json:"synthetic,omitempty"`
	Importance          *float64 `json:"importance,omitempty"`
	Recency             *float64 `json:"rec,omitempty"`
	Usage               *float64 `json:"use,omitempty"`
	StateFactor         *float64 `json:"state_factor,omitempty"`
}

// Filter limits the search scope.
type Filter struct {
	Source   string // "memory", "lineage", or empty for all
	Category string // "decision", "pattern", "gotcha", or empty for all
	Limit    int    // max results (default 5)
}

// Engine performs lexical BM25 search over documents.
type Engine struct{ now func() time.Time }

// NewEngine creates a new search engine instance.
func NewEngine() *Engine {
	return &Engine{now: func() time.Time { return time.Now().UTC() }}
}

// NewEngineWithClock provides deterministic recency scoring for callers and tests.
func NewEngineWithClock(now func() time.Time) *Engine {
	if now == nil {
		return NewEngine()
	}
	return &Engine{now: now}
}

// Search ranks documents against the query string using BM25 scoring.
func (e *Engine) Search(_ context.Context, docs []Document, query string, filter Filter) []Result {
	if len(docs) == 0 || strings.TrimSpace(query) == "" {
		return nil
	}

	filtered := make([]Document, 0, len(docs))
	for _, doc := range docs {
		if filter.Source != "" && !strings.EqualFold(doc.Source, filter.Source) {
			continue
		}
		if filter.Category != "" && !strings.EqualFold(doc.Category, filter.Category) {
			continue
		}
		filtered = append(filtered, doc)
	}

	if len(filtered) == 0 {
		return nil
	}

	queryTokens := tokenize(query)
	if len(queryTokens) == 0 {
		return nil
	}

	// Keep legacy BM25 for non-memory sources. Project decisions have an FTS5
	// score and use the approved D3 factors below.
	legacyScores := make(map[string]float64)
	for _, result := range rankBM25(filtered, queryTokens) {
		legacyScores[documentKey(result.Document)] = result.Score
	}
	var maxFTSRelevance float64
	for _, doc := range filtered {
		if doc.FTSBM25 == nil {
			continue
		}
		relevance := -*doc.FTSBM25
		if relevance > maxFTSRelevance {
			maxFTSRelevance = relevance
		}
	}
	results := make([]Result, 0, len(filtered))
	for _, doc := range filtered {
		if doc.FTSBM25 != nil {
			now := time.Now().UTC()
			if e.now != nil {
				now = e.now().UTC()
			}
			result := scoreProjectMemory(doc, maxFTSRelevance, now)
			results = append(results, result)
			continue
		}
		if score, ok := legacyScores[documentKey(doc)]; ok {
			results = append(results, Result{
				Document: doc, Score: score, ScoreBreakdown: ScoreBreakdown{Relevance: score, BaseScore: score, SupersedesFactor: 1},
			})
		}
	}
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Score == results[j].Score {
			if results[i].Document.ID == results[j].Document.ID {
				return results[i].Document.Source < results[j].Document.Source
			}
			return results[i].Document.ID < results[j].Document.ID
		}
		return results[i].Score > results[j].Score
	})

	limit := filter.Limit
	if limit <= 0 {
		limit = 5
	}

	results = applySupersedesAndPromote(results, filtered, limit, queryTokens, maxFTSRelevance, e.clockNow())

	// Generate relevant snippets and attach bounded 1-hop relation metadata.
	for i := range results {
		snippet := extractSnippet(results[i].Document.Content, queryTokens)
		if results[i].Document.SupersededBy != "" {
			results[i].SupersededBy = results[i].Document.SupersededBy
			snippet = fmt.Sprintf("[SUPERSEDED BY %s] %s", results[i].Document.SupersededBy, snippet)
		}
		if len(results[i].Document.RelatedRecords) > 0 {
			n := len(results[i].Document.RelatedRecords)
			if n > maxRelatedPerResult {
				n = maxRelatedPerResult
			}
			rel := make([]relations.LinkedRecord, n)
			copy(rel, results[i].Document.RelatedRecords[:n])
			results[i].RelatedRecords = rel
		}
		results[i].Snippet = snippet
	}

	return results
}

func (e *Engine) clockNow() time.Time {
	if e.now != nil {
		return e.now().UTC()
	}
	return time.Now().UTC()
}

func documentKey(doc Document) string { return doc.Source + "\x00" + doc.ID }

func scoreProjectMemory(doc Document, maxFTSRelevance float64, now time.Time) Result {
	rawRelevance := -*doc.FTSBM25
	relevance := 0.0
	if rawRelevance > 0 && maxFTSRelevance > 0 {
		relevance = math.Min(1, rawRelevance/maxFTSRelevance)
	}
	importance := project.DefaultImportance(project.Category(doc.Category))
	if doc.Importance != nil {
		importance = math.Max(0, math.Min(1, *doc.Importance))
	}
	policy := project.RankingPolicyForCategory(project.Category(doc.Category))
	accessTime := doc.CreatedAt
	if doc.LastAccessedAt != nil && !doc.LastAccessedAt.IsZero() {
		accessTime = *doc.LastAccessedAt
	}
	daysSince := 0.0
	if !accessTime.IsZero() {
		daysSince = math.Max(0, now.Sub(accessTime).Hours()/24)
	}
	recency := math.Pow(2, -daysSince/policy.HalfLifeDays)
	uses := math.Max(0, float64(doc.AccessCount))
	usage := math.Min(1, math.Log1p(uses)/math.Log(21))
	stateFactor := project.RankingStateFactor(project.MemoryState(doc.State))
	score := (project.MemoryRankingRelevanceWeight*relevance +
		project.MemoryRankingImportanceWeight*importance +
		project.MemoryRankingRecencyWeight*recency +
		project.MemoryRankingUsageWeight*usage) * stateFactor
	return Result{
		Document: doc,
		Score:    score,
		ScoreBreakdown: ScoreBreakdown{
			Relevance: relevance, Importance: floatPointer(importance),
			Recency: floatPointer(recency), Usage: floatPointer(usage),
			StateFactor: floatPointer(stateFactor), BaseScore: score, SupersedesFactor: 1,
		},
	}
}

func floatPointer(value float64) *float64 { return &value }

func applySupersedesAndPromote(results []Result, filtered []Document, limit int, queryTokens []string, maxFTSRelevance float64, now time.Time) []Result {
	if len(results) == 0 {
		return results
	}
	// Save full rankings before truncation. A successor promoted into the final
	// page must retain its own score and D3 breakdown when it already ranked.
	rankedByID := make(map[string]Result, len(results))
	for _, result := range results {
		rankedByID[result.Document.ID] = result
	}
	hasSupersedes := false
	for i := range results {
		if results[i].Document.SupersededBy != "" {
			results[i].Score *= supersedesPenaltyFactor
			results[i].ScoreBreakdown.SupersedesFactor = supersedesPenaltyFactor
			hasSupersedes = true
		}
	}
	if hasSupersedes {
		sort.SliceStable(results, func(i, j int) bool {
			if results[i].Score == results[j].Score {
				return results[i].Document.ID < results[j].Document.ID
			}
			return results[i].Score > results[j].Score
		})
	}
	if len(results) > limit {
		results = results[:limit]
	}
	if !hasSupersedes {
		return results
	}

	docByID := make(map[string]Document, len(filtered))
	for _, d := range filtered {
		docByID[d.ID] = d
	}

	present := make(map[string]bool, len(results))
	for _, r := range results {
		present[r.Document.ID] = true
	}

	// Inject missing successors or promote successors that scored lower than
	// the superseded record they replaced.
	for i := range results {
		succID := results[i].Document.SupersededBy
		if succID == "" {
			continue
		}
		if present[succID] {
			for j := range results {
				if results[j].Document.ID == succID && results[j].Score <= results[i].Score {
					promoteResult(&results[j], results[i].Score+1e-6)
				}
			}
		} else if succDoc, ok := docByID[succID]; ok {
			successor, hasRankedResult := rankedByID[succID]
			if !hasRankedResult {
				successor = scoreUnrankedSuccessor(succDoc, queryTokens, maxFTSRelevance, now)
			}
			if successor.Document.SupersededBy != "" {
				successor.Score *= supersedesPenaltyFactor
				successor.ScoreBreakdown.SupersedesFactor = supersedesPenaltyFactor
			}
			if successor.Score <= results[i].Score {
				promoteResult(&successor, results[i].Score+1e-6)
			}
			results = append(results, successor)
			present[succID] = true
		}
	}

	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Score == results[j].Score {
			return results[i].Document.ID < results[j].Document.ID
		}
		return results[i].Score > results[j].Score
	})
	if len(results) > limit {
		results = results[:limit]
	}
	return results
}

func promoteResult(result *Result, target float64) {
	result.ScoreBreakdown.PromotionAdjustment += target - result.Score
	result.Score = target
}

func scoreUnrankedSuccessor(doc Document, queryTokens []string, maxFTSRelevance float64, now time.Time) Result {
	if doc.FTSBM25 != nil {
		return scoreProjectMemory(doc, maxFTSRelevance, now)
	}
	for _, result := range rankBM25([]Document{doc}, queryTokens) {
		result.ScoreBreakdown.BaseScore = result.Score
		result.ScoreBreakdown.SupersedesFactor = 1
		return result
	}
	// No lexical candidate exists. The explicit synthetic zero base plus the
	// promotion adjustment below still reconstructs the final score exactly.
	return Result{Document: doc, Score: 0, ScoreBreakdown: ScoreBreakdown{SupersedesFactor: 1, Synthetic: true}}
}

func tokenize(text string) []string {
	var tokens []string
	var current strings.Builder
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			current.WriteRune(r)
		} else if current.Len() > 0 {
			tok := current.String()
			if len(tok) > 1 {
				tokens = append(tokens, tok)
			}
			current.Reset()
		}
	}
	if current.Len() > 1 {
		tokens = append(tokens, current.String())
	}
	return tokens
}

func rankBM25(docs []Document, queryTokens []string) []Result {
	const k1 = 1.2
	const b = 0.75

	numDocs := float64(len(docs))
	docTokenCounts := make([]map[string]int, len(docs))
	docLengths := make([]float64, len(docs))
	var totalLength float64

	docFreq := make(map[string]int)

	for i, doc := range docs {
		tokens := tokenize(doc.Title + " " + doc.Content)
		docLengths[i] = float64(len(tokens))
		totalLength += docLengths[i]

		counts := make(map[string]int)
		for _, tok := range tokens {
			counts[tok]++
		}
		docTokenCounts[i] = counts

		for tok := range counts {
			docFreq[tok]++
		}
	}

	avgDocLen := totalLength / math.Max(1.0, numDocs)

	var scored []Result
	for i, doc := range docs {
		var score float64
		counts := docTokenCounts[i]
		docLen := docLengths[i]

		for _, qTok := range queryTokens {
			freq, ok := counts[qTok]
			if !ok {
				continue
			}
			df := float64(docFreq[qTok])
			// Standard IDF formula with smoothing
			idf := math.Log(1.0 + (numDocs-df+0.5)/(df+0.5))
			if idf < 0.1 {
				idf = 0.1
			}

			tf := float64(freq)
			numerator := tf * (k1 + 1.0)
			denominator := tf + k1*(1.0-b+b*(docLen/avgDocLen))
			score += idf * (numerator / denominator)

			// Boost if query token appears in Title
			if strings.Contains(strings.ToLower(doc.Title), qTok) {
				score += 1.5
			}
		}

		if score > 0 {
			scored = append(scored, Result{
				Document: doc,
				Score:    score,
			})
		}
	}

	sort.Slice(scored, func(i, j int) bool {
		return scored[i].Score > scored[j].Score
	})

	return scored
}

func extractSnippet(content string, queryTokens []string) string {
	lowerContent := strings.ToLower(content)
	bestIndex := -1
	for _, tok := range queryTokens {
		idx := strings.Index(lowerContent, tok)
		if idx != -1 && (bestIndex == -1 || idx < bestIndex) {
			bestIndex = idx
		}
	}

	if bestIndex == -1 {
		if len(content) <= 160 {
			return strings.TrimSpace(content)
		}
		return strings.TrimSpace(content[:160]) + "..."
	}

	start := bestIndex - 60
	if start < 0 {
		start = 0
	}
	end := bestIndex + 100
	if end > len(content) {
		end = len(content)
	}

	snippet := strings.TrimSpace(content[start:end])
	if start > 0 {
		snippet = "..." + snippet
	}
	if end < len(content) {
		snippet = snippet + "..."
	}
	return snippet
}
