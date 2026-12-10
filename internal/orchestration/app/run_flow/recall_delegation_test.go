package run_flow_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

type recallContextStub struct {
	mu        sync.Mutex
	result    run_flow.RecallContextResult
	recordErr error
	budgets   []int
	recorded  [][]run_flow.RecalledMemory
}

func (s *recallContextStub) RetrieveContext(ctx context.Context, query string) (string, error) {
	result, err := s.RecallContext(ctx, query, run_flow.DefaultRecallTokenBudget)
	return result.Context, err
}

func (s *recallContextStub) RecallContext(_ context.Context, _ string, budget int) (run_flow.RecallContextResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.budgets = append(s.budgets, budget)
	return s.result, nil
}

func (s *recallContextStub) RecordUsed(_ context.Context, used []run_flow.RecalledMemory) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recorded = append(s.recorded, append([]run_flow.RecalledMemory(nil), used...))
	return s.recordErr
}

func TestDelegatedRecallPersistsMemoryEventsAndBatchesAccessAtClose(t *testing.T) {
	worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: "the work"}}}
	reviewer := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		{Output: "ok"}, {Output: "ok"}, {Output: "ok"}, {Output: "ok"}, {Output: "ok"},
	}}
	ctxProvider := &recallContextStub{result: run_flow.RecallContextResult{
		Context: "Approved memory: preserve API compatibility.",
		Used:    []run_flow.RecalledMemory{{ID: "memory-1", Score: 0.91}},
	}}
	req := delegatedRequest(worker, reviewer, newMemorySink(), &delegatedMaterializer{})
	result, err := run_flow.NewService().WithContextRetriever(ctxProvider).RunDelegated(context.Background(), req)
	if err != nil {
		t.Fatalf("RunDelegated: %v", err)
	}
	if result == nil || result.Lineage == nil {
		t.Fatal("RunDelegated returned no lineage")
	}
	if got := len(ctxProvider.recorded); got != 1 {
		t.Fatalf("RecordUsed calls = %d, want one batch at flow close", got)
	}
	if got := ctxProvider.recorded[0]; len(got) != 1 || got[0].ID != "memory-1" || got[0].Score != 0.91 {
		t.Fatalf("recorded batch = %#v", got)
	}
	if len(ctxProvider.budgets) == 0 {
		t.Fatal("RecallContext was not called")
	}
	for _, budget := range ctxProvider.budgets {
		if budget != run_flow.DefaultRecallTokenBudget {
			t.Errorf("recall budget = %d, want %d", budget, run_flow.DefaultRecallTokenBudget)
		}
	}
	if len(result.Lineage.MemoryRecallEvents) == 0 {
		t.Fatal("lineage has no memory_recalled event")
	}
	found := false
	for _, event := range result.Lineage.MemoryRecallEvents {
		if event.Event == "memory_recalled" && len(event.IDs) == 1 && event.IDs[0] == "memory-1" && len(event.Scores) == 1 && event.Scores[0] == 0.91 {
			found = true
		}
	}
	if !found {
		t.Fatalf("lineage recall events do not contain ID/score: %#v", result.Lineage.MemoryRecallEvents)
	}
}

func TestDelegatedRecallFailureIsRecordedOnLineageAndInjectedAsNotice(t *testing.T) {
	worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: "the work"}}}
	reviewer := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		{Output: "ok"}, {Output: "ok"}, {Output: "ok"}, {Output: "ok"}, {Output: "ok"},
	}}
	ctxProvider := &recallContextStub{result: run_flow.RecallContextResult{Notice: "Project memory recall failed: database locked"}}
	req := delegatedRequest(worker, reviewer, newMemorySink(), &delegatedMaterializer{})
	result, err := run_flow.NewService().WithContextRetriever(ctxProvider).RunDelegated(context.Background(), req)
	if err != nil {
		t.Fatalf("RunDelegated: %v", err)
	}
	if result == nil || result.Lineage == nil {
		t.Fatal("RunDelegated returned no lineage")
	}
	if len(result.Lineage.MemoryRecallEvents) == 0 {
		t.Fatal("lineage has no recall failure event")
	}
	if len(worker.requests) == 0 || !strings.Contains(worker.requests[0].Prompt, "database locked") {
		t.Fatalf("worker prompt does not carry recall warning: %#v", worker.requests)
	}
	for _, event := range result.Lineage.MemoryRecallEvents {
		if event.Event == "memory_recall_failed" && event.Reason == "Project memory recall failed: database locked" {
			return
		}
	}
	t.Fatalf("lineage has no expected memory_recall_failed event: %#v", result.Lineage.MemoryRecallEvents)
}

func TestDelegatedRecallResumptionStartsAndFlushesItsOwnBatch(t *testing.T) {
	ctxProvider := &recallContextStub{result: run_flow.RecallContextResult{
		Context: "Approved memory for resumed review.",
		Used:    []run_flow.RecalledMemory{{ID: "memory-resume", Score: 0.72}},
	}}
	worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		{Output: `PANDORX_NEEDS_INPUT {"question":"Which deployment target?","options":[{"label":"staging"}]}`},
		{Output: "the work"},
	}}
	request := delegatedRequest(worker, &scriptedProvider{name: "mock"}, newMemorySink(), &delegatedMaterializer{})
	request.Lenses = []orchestration.Lens{orchestration.LensSpecsContract, orchestration.LensReuseCohesion}
	request.ReviewJobID = "job-recall-resume"
	request.RequireReviewApproval = true
	service := run_flow.NewService().WithContextRetriever(ctxProvider)
	paused, err := service.RunDelegated(context.Background(), request)
	if err != nil {
		t.Fatalf("initial RunDelegated: %v", err)
	}
	if paused.InputQuestion.Question == "" {
		t.Fatalf("initial result = %+v, want needs-input checkpoint", paused)
	}

	request.ResumeLineage = paused.Lineage
	request.WorkPrompt += " Human answer: staging."
	completed, err := service.RunDelegated(context.Background(), request)
	if err != nil {
		t.Fatalf("resumed RunDelegated: %v", err)
	}
	if completed.Lineage.ID != paused.Lineage.ID {
		t.Fatalf("resumed lineage ID = %q, want %q", completed.Lineage.ID, paused.Lineage.ID)
	}
	if len(ctxProvider.recorded) != 2 {
		t.Fatalf("access batches = %d, want one for initial execution and one for resume", len(ctxProvider.recorded))
	}
	if len(completed.Lineage.MemoryRecallEvents) < 2 {
		t.Fatalf("resumed lineage did not retain recall events: %#v", completed.Lineage.MemoryRecallEvents)
	}
}
