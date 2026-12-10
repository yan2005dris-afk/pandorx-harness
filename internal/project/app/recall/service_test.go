package recall

import (
	"context"
	"errors"
	"reflect"
	"testing"

	context_mgmt "github.com/yan2005dris-afk/pandorx/internal/context_mgmt/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/search"
)

type searchStub struct {
	results []search.Result
	err     error
	query   string
	filter  search.Filter
	calls   int
}

func (s *searchStub) Search(_ context.Context, query string, filter search.Filter, _ ...search.QueryDocumentSource) ([]search.Result, error) {
	s.query, s.filter, s.calls = query, filter, s.calls+1
	return s.results, s.err
}

type recorderStub struct {
	calls int
	ids   []string
	err   error
}

func (r *recorderStub) RecordAccess(_ context.Context, ids []string) error {
	r.calls++
	r.ids = append([]string(nil), ids...)
	return r.err
}

func TestRecallFiltersUnapprovedAndNeedsReviewAndUsesSearchRequest(t *testing.T) {
	searcher := &searchStub{results: []search.Result{
		result("approved", "approved", false, 0.9, "Keep this", "valid memory"),
		result("proposed", "proposed", false, 1, "Do not inject", "pending"),
		result("review", "approved", true, 1, "Do not inject", "migration review"),
	}}
	got, err := NewService(searcher, nil, nil).Recall(context.Background(), "task text", 100, Options{Category: "decision", Limit: 7})
	if err != nil {
		t.Fatalf("Recall error = %v", err)
	}
	if !reflect.DeepEqual(got.Used, []Used{{ID: "approved", Score: 0.9}}) {
		t.Fatalf("Used = %+v", got.Used)
	}
	if got.Context == "" || searcher.query != "task text" || searcher.filter.Source != "memory" || searcher.filter.Category != "decision" || searcher.filter.Limit != 7 {
		t.Fatalf("context/request = (%q, %+v, %q)", got.Context, searcher.filter, searcher.query)
	}
}

func TestRecallRequiresPositiveTokenBudget(t *testing.T) {
	service := NewService(&searchStub{}, nil, nil)
	for _, budget := range []int{0, -1} {
		if _, err := service.Recall(context.Background(), "task", budget, Options{}); err == nil {
			t.Errorf("Recall budget %d: expected a validation error", budget)
		}
	}
}

func TestRecallUsesMMRDiversityAndIDTieBreak(t *testing.T) {
	searcher := &searchStub{results: []search.Result{
		result("b", "approved", false, 1, "shared alpha", "topic shared alpha"),
		result("a", "approved", false, 1, "shared alpha", "topic shared alpha"),
		result("c", "approved", false, 0.7, "different", "unrelated distinct"),
	}}
	got, err := NewService(searcher, nil, nil).Recall(context.Background(), "topic", 100, Options{Limit: 2})
	if err != nil {
		t.Fatalf("Recall error = %v", err)
	}
	if len(got.Used) != 2 || got.Used[0].ID != "a" || got.Used[1].ID != "c" {
		t.Fatalf("MMR selection = %+v, want [a c]", got.Used)
	}
}

func TestRecallHonorsTokenBudget(t *testing.T) {
	doc := search.Document{ID: "one", State: "approved", Title: "One useful title", Content: "A short memory."}
	searcher := &searchStub{results: []search.Result{{Document: doc, Score: 1}}}
	budget := context_mgmt.NewHeuristicCounter().CountTokens(formatDocument(doc))
	got, err := NewService(searcher, nil, nil).Recall(context.Background(), "memory", budget, Options{})
	if err != nil || len(got.Used) != 1 {
		t.Fatalf("exact-fit Recall = %+v, error %v", got, err)
	}
	got, err = NewService(searcher, nil, nil).Recall(context.Background(), "memory", budget-1, Options{})
	if err != nil || len(got.Used) != 0 || got.Context != "" {
		t.Fatalf("over-budget Recall = %+v, error %v", got, err)
	}
}

func TestRecallSearchErrorIsNoticeAndNotFatal(t *testing.T) {
	got, err := NewService(&searchStub{err: errors.New("offline")}, nil, nil).Recall(context.Background(), "task", 20, Options{})
	if err != nil || got.Notice == "" || got.Context != "" || len(got.Used) != 0 {
		t.Fatalf("Recall = %+v, error %v; want empty result with notice", got, err)
	}
}

func TestRecordUsedCallsRecorderOnceWithDeduplicatedBatch(t *testing.T) {
	recorder := &recorderStub{}
	svc := NewService(&searchStub{}, nil, recorder)
	used := []Used{{ID: "b"}, {ID: "a"}, {ID: "b"}, {ID: ""}}
	if err := svc.RecordUsed(context.Background(), used); err != nil {
		t.Fatalf("RecordUsed error = %v", err)
	}
	if recorder.calls != 1 || !reflect.DeepEqual(recorder.ids, []string{"a", "b"}) {
		t.Fatalf("recorder calls/IDs = %d/%v, want 1/[a b]", recorder.calls, recorder.ids)
	}
}

func result(id, state string, needsReview bool, score float64, title, content string) search.Result {
	return search.Result{Document: search.Document{ID: id, Source: "memory", State: state, NeedsReview: needsReview, Title: title, Content: content}, Score: score}
}
