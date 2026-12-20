package cli

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/memory"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

type recallServiceStub struct {
	result memory.RecallResult
	err    error
	query  string
	budget int
	used   []memory.Used
}

func (s *recallServiceStub) Recall(_ context.Context, query string, budget int, _ memory.Options) (memory.RecallResult, error) {
	s.query, s.budget = query, budget
	return s.result, s.err
}

func (s *recallServiceStub) RecordUsed(_ context.Context, used []memory.Used) error {
	s.used = append(s.used, used...)
	return nil
}

type lineageRetrieverStub struct {
	text string
	err  error
}

func (s lineageRetrieverStub) RetrieveContext(context.Context, string) (string, error) {
	return s.text, s.err
}

func TestDelegationRecallContextKeepsLineagesAndUsesExplicitBudget(t *testing.T) {
	service := &recallServiceStub{result: memory.RecallResult{
		Context: "## deployment\nUse blue green releases.",
		Used:    []memory.Used{{ID: "mem-1", Score: 0.83}},
	}}
	retriever := &delegationContextRetriever{recall: service, lineages: lineageRetrieverStub{text: "- [lineage/step] prior deployment"}}

	got, err := retriever.RecallContext(context.Background(), "deploy safely", 777)
	if err != nil {
		t.Fatalf("RecallContext: %v", err)
	}
	if service.query != "deploy safely" || service.budget != 777 {
		t.Fatalf("Recall query/budget = (%q, %d), want (%q, 777)", service.query, service.budget, "deploy safely")
	}
	if !strings.Contains(got.Context, "Memoria aprobada del proyecto") || !strings.Contains(got.Context, "Historial de ejecuciones") {
		t.Fatalf("context does not preserve both sources: %q", got.Context)
	}
	if len(got.Used) != 1 || got.Used[0] != (run_flow.RecalledMemory{ID: "mem-1", Score: 0.83}) {
		t.Fatalf("used = %#v", got.Used)
	}
	if got.Notice != "" {
		t.Fatalf("notice = %q, want empty", got.Notice)
	}
}

func TestDelegationRecallFailureReturnsExplicitNoticeAndDoesNotDropLineages(t *testing.T) {
	service := &recallServiceStub{result: memory.RecallResult{Notice: "Project memory recall failed: database locked"}, err: errors.New("cancelled")}
	retriever := &delegationContextRetriever{recall: service, lineages: lineageRetrieverStub{text: "prior run"}}

	if _, err := retriever.RecallContext(context.Background(), "task", run_flow.DefaultRecallTokenBudget); err == nil {
		t.Fatal("RecallContext error = nil, want retrieval failure")
	}

	service.err = nil
	got, err := retriever.RecallContext(context.Background(), "task", run_flow.DefaultRecallTokenBudget)
	if err != nil {
		t.Fatalf("RecallContext notice: %v", err)
	}
	if !strings.Contains(got.Notice, "database locked") || !strings.Contains(got.Context, "prior run") {
		t.Fatalf("context/notice = (%q, %q), want notice and retained lineage", got.Context, got.Notice)
	}
}

func TestDelegationRecallRecordsUsedBatch(t *testing.T) {
	service := &recallServiceStub{}
	retriever := &delegationContextRetriever{recall: service}
	used := []run_flow.RecalledMemory{{ID: "mem-2", Score: 0.4}}
	if err := retriever.RecordUsed(context.Background(), used); err != nil {
		t.Fatalf("RecordUsed: %v", err)
	}
	if len(service.used) != 1 || service.used[0] != (memory.Used{ID: "mem-2", Score: 0.4}) {
		t.Fatalf("recorded used = %#v", service.used)
	}
}
