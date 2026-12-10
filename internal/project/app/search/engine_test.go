package search_test

import (
	"context"
	"math"
	"testing"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/search"
)

func TestEngine_BM25Search(t *testing.T) {
	docs := []search.Document{
		{
			ID:        "dec-01",
			Source:    "memory",
			Category:  "decision",
			Title:     "PostgreSQL Database Selection",
			Content:   "We chose PostgreSQL because of ACID compliance, JSONB support, and mature connection pooling.",
			CreatedAt: time.Now(),
		},
		{
			ID:        "dec-02",
			Source:    "memory",
			Category:  "decision",
			Title:     "Redis Caching Layer",
			Content:   "Redis is used for caching high-frequency queries and session state.",
			CreatedAt: time.Now(),
		},
		{
			ID:        "gotcha-01",
			Source:    "memory",
			Category:  "gotcha",
			Title:     "PostgreSQL Connection Starvation",
			Content:   "Avoid opening unpooled connections in goroutines; use pgxpool with max 20 connections.",
			CreatedAt: time.Now(),
		},
	}

	engine := search.NewEngine()

	// Search for postgresql
	results := engine.Search(context.Background(), docs, "postgresql", search.Filter{Limit: 5})
	if len(results) != 2 {
		t.Fatalf("expected 2 results for postgresql, got %d", len(results))
	}
	if results[0].Document.ID != "dec-01" && results[0].Document.ID != "gotcha-01" {
		t.Fatalf("unexpected top match: %s", results[0].Document.ID)
	}

	// Filter by category
	gotchaResults := engine.Search(context.Background(), docs, "postgresql", search.Filter{Category: "gotcha", Limit: 5})
	if len(gotchaResults) != 1 {
		t.Fatalf("expected 1 gotcha result, got %d", len(gotchaResults))
	}
	if gotchaResults[0].Document.ID != "gotcha-01" {
		t.Errorf("expected gotcha-01, got %s", gotchaResults[0].Document.ID)
	}
}

func TestProjectMemoryRankingHandlesBM25AndBreakdown(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	created := now.Add(-365 * 24 * time.Hour)
	importance := 0.8
	zero, negative := 0.0, -2.0
	docs := []search.Document{
		{ID: "b", Source: "memory", Category: "decision", Title: "query", State: "approved", Importance: &importance, CreatedAt: created, FTSBM25: &zero},
		{ID: "a", Source: "memory", Category: "decision", Title: "query", State: "approved", Importance: &importance, CreatedAt: created, FTSBM25: &zero},
		{ID: "c", Source: "memory", Category: "decision", Title: "query", State: "approved", Importance: &importance, CreatedAt: created, FTSBM25: &negative},
	}
	results := search.NewEngineWithClock(func() time.Time { return now }).Search(context.Background(), docs, "query", search.Filter{Limit: 5})
	if len(results) != 3 {
		t.Fatalf("results = %d, want 3", len(results))
	}
	if results[0].Document.ID != "c" {
		t.Fatalf("negative BM25 should rank above zero BM25, got %s", results[0].Document.ID)
	}
	if results[1].Document.ID != "a" || results[2].Document.ID != "b" {
		t.Fatalf("equal scores not ordered by ID: %s, %s", results[1].Document.ID, results[2].Document.ID)
	}
	for _, result := range results {
		if math.IsNaN(result.Score) || math.IsInf(result.Score, 0) {
			t.Fatalf("invalid score for %s: %v", result.Document.ID, result.Score)
		}
		if result.ScoreBreakdown.Importance == nil || result.ScoreBreakdown.Recency == nil || result.ScoreBreakdown.Usage == nil || result.ScoreBreakdown.StateFactor == nil {
			t.Fatalf("missing project-memory score factors: %+v", result.ScoreBreakdown)
		}
	}
	if got := *results[1].ScoreBreakdown.Recency; math.Abs(got-0.5) > 1e-9 {
		t.Fatalf("recency = %v, want .5", got)
	}
}

func TestRankingPolicyDefaults(t *testing.T) {
	tests := []struct {
		category             project.Category
		importance, halfLife float64
	}{
		{project.CategoryDecision, .8, 365}, {project.CategoryConstraint, .9, 730},
		{project.CategoryConvention, .7, 365}, {project.CategoryGotcha, .7, 180},
		{project.CategoryProposal, .4, 60}, {project.CategoryHistory, .3, 30},
		{project.CategoryGitProfile, .9, 730},
	}
	for _, tt := range tests {
		policy := project.RankingPolicyForCategory(tt.category)
		if policy.DefaultImportance != tt.importance || policy.HalfLifeDays != tt.halfLife {
			t.Errorf("%s policy = %+v", tt.category, policy)
		}
	}
}

func TestSupersedesPenaltyAndExistingSuccessorPromotionBreakdown(t *testing.T) {
	oldBM25, newBM25 := -4.0, -0.01
	oldImportance, newImportance := 0.9, 0.1
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	docs := []search.Document{
		{ID: "old", Source: "memory", Category: "decision", Title: "query old", State: "approved", Importance: &oldImportance, SupersededBy: "new", FTSBM25: &oldBM25},
		{ID: "new", Source: "memory", Category: "decision", Title: "query new", State: "approved", Importance: &newImportance, FTSBM25: &newBM25},
	}
	results := search.NewEngineWithClock(func() time.Time { return now }).Search(context.Background(), docs, "query", search.Filter{Limit: 5})
	byID := make(map[string]search.Result)
	for _, result := range results {
		byID[result.Document.ID] = result
	}
	old, successor := byID["old"], byID["new"]
	if old.ScoreBreakdown.SupersedesFactor != 0.25 {
		t.Fatalf("old supersedes factor = %v", old.ScoreBreakdown.SupersedesFactor)
	}
	if successor.ScoreBreakdown.PromotionAdjustment <= 0 {
		t.Fatalf("successor was not promoted: %+v", successor.ScoreBreakdown)
	}
	assertReconstructsScore(t, old)
	assertReconstructsScore(t, successor)
}

func TestMissingUnrankedSuccessorGetsExplicitSyntheticBreakdown(t *testing.T) {
	oldBM25 := -4.0
	importance := 0.9
	docs := []search.Document{
		{ID: "old", Source: "memory", Category: "decision", Title: "query old", State: "approved", Importance: &importance, SupersededBy: "new", FTSBM25: &oldBM25},
		{ID: "new", Source: "memory", Category: "decision", Title: "unrelated", State: "approved", Importance: &importance},
	}
	results := search.NewEngine().Search(context.Background(), docs, "query", search.Filter{Limit: 1})
	if len(results) != 1 || results[0].Document.ID != "new" {
		t.Fatalf("promoted results = %+v", results)
	}
	successor := results[0]
	if !successor.ScoreBreakdown.Synthetic {
		t.Fatalf("expected explicit synthetic breakdown: %+v", successor.ScoreBreakdown)
	}
	if successor.ScoreBreakdown.PromotionAdjustment <= 0 {
		t.Fatalf("missing promotion adjustment: %+v", successor.ScoreBreakdown)
	}
	assertReconstructsScore(t, successor)
}

func assertReconstructsScore(t *testing.T, result search.Result) {
	t.Helper()
	reconstructed := result.ScoreBreakdown.BaseScore*result.ScoreBreakdown.SupersedesFactor + result.ScoreBreakdown.PromotionAdjustment
	if math.Abs(result.Score-reconstructed) > 1e-12 {
		t.Fatalf("score %v != reconstructed %v from %+v", result.Score, reconstructed, result.ScoreBreakdown)
	}
}
