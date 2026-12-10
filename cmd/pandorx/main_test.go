package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	context_mgmt "github.com/yan2005dris-afk/pandorx/internal/context_mgmt/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/search"
)

// TestRootCommandRegistersAgent pins that the external agent registry is
// reachable from the root command, not only from its own adapter test.
func TestRootCommandRegistersAgent(t *testing.T) {
	root := newRootCmd()

	var found bool
	for _, cmd := range root.Commands() {
		if cmd.Name() == "agent" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("the root command does not register the agent command family")
	}
}

// TestRootCommandKeepsExistingCommands pins that registering the agent
// family did not shadow or drop any existing command.
func TestRootCommandKeepsExistingCommands(t *testing.T) {
	root := newRootCmd()

	got := map[string]bool{}
	for _, cmd := range root.Commands() {
		got[cmd.Name()] = true
	}
	for _, want := range []string{"init", "run", "lineage", "capability", "config", "version", "agent", "project", "db"} {
		if !got[want] {
			t.Errorf("root command is missing %q", want)
		}
	}
}

type contextSourceStub []search.Document

func (s contextSourceStub) CollectSearchCandidates(context.Context, string, int) ([]search.Document, error) {
	return []search.Document(s), nil
}

type accessRecorderStub struct {
	ids []string
	err error
}

func (r *accessRecorderStub) RecordAccess(_ context.Context, ids []string) error {
	r.ids = append(r.ids, ids...)
	return r.err
}

type failingContextSource struct{}

func (failingContextSource) CollectSearchCandidates(context.Context, string, int) ([]search.Document, error) {
	return nil, errors.New("source unavailable")
}

type runProviderStub struct {
	requests []run_flow.ProviderRequest
}

func (p *runProviderStub) Name() string { return "orchestrator" }

func (p *runProviderStub) Complete(_ context.Context, request run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	p.requests = append(p.requests, request)
	return run_flow.ProviderResponse{Output: "Plan complete."}, nil
}

func (p *runProviderStub) CountChangedLines(string, string) int { return 0 }

func runFlowSpecForRecallTest() *orchestration.FlowSpec {
	return &orchestration.FlowSpec{
		Name:      "memory-recall-run-test",
		Providers: []orchestration.ProviderRef{{Name: "orchestrator", Provider: "test-provider", Model: "test-model"}},
		Steps: []orchestration.StepSpec{
			{Name: "coordinate", Role: "orchestrator", ProviderRef: "orchestrator", PromptTemplate: "Task: {{task}}"},
			{Name: "implement", Role: "implementer", ProviderRef: "orchestrator", PromptTemplate: "Implement: {{previous_output}}"},
			{Name: "review", Role: "reviewer", ProviderRef: "orchestrator", PromptTemplate: "Review: {{previous_output}}", Lenses: []string{"specs-contract"}},
		},
	}
}

func runWithContextRetriever(t *testing.T, retriever run_flow.ContextRetriever) (*run_flow.RunFlowResult, *runProviderStub, *orchsqlite.BoltSink) {
	t.Helper()
	sink, err := orchsqlite.Open(filepath.Join(t.TempDir(), "run.db"))
	if err != nil {
		t.Fatalf("open lineage sink: %v", err)
	}
	t.Cleanup(func() { _ = sink.Close() })
	provider := &runProviderStub{}
	result, err := run_flow.NewService().WithContextRetriever(retriever).Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: runFlowSpecForRecallTest(), Task: "parser design", Providers: []run_flow.Provider{provider}, Sink: sink, DirectFulfillment: true,
	})
	if err != nil {
		t.Fatalf("run flow: %v", err)
	}
	return result, provider, sink
}

func TestMemoryContextRetrieverUsesRecallAndKeepsSecondaryHistory(t *testing.T) {
	project := contextSourceStub{
		{ID: "approved", Source: "memory", Category: "decision", Title: "Approved rule", Content: "Use Go modules with the parser", State: "approved"},
		{ID: "proposal", Source: "memory", Category: "proposal", Title: "Unconfirmed idea", Content: "Use another parser tool", State: "proposed"},
		{ID: "needs-review", Source: "memory", Category: "convention", Title: "Pending migration", Content: "Review parser before use", State: "approved", NeedsReview: true},
		{ID: "worklog", Source: "memory", Category: "worklog", Title: "Recent implementation", Content: "Changed the parser"},
	}
	lineage := contextSourceStub{{ID: "lineage", Source: "lineage", Category: "run", Title: "Previous run", Content: "The parser tests passed"}}
	recorder := &accessRecorderStub{}
	retriever := newMemoryContextRetriever(project, lineage, recorder)

	got, err := retriever.RetrieveContext(context.Background(), "parser")
	if err != nil {
		t.Fatalf("RetrieveContext: %v", err)
	}
	if !strings.Contains(got, "Approved rule") {
		t.Fatalf("context omitted approved memory: %s", got)
	}
	if strings.Contains(got, "Unconfirmed idea") || strings.Contains(got, "Pending migration") {
		t.Fatalf("context included an unapproved or pending memory: %s", got)
	}
	if !strings.Contains(got, "Recent implementation") && !strings.Contains(got, "Previous run") {
		t.Fatalf("context omitted both worklog and lineage secondary sources: %s", got)
	}
	if len(recorder.ids) != 1 || recorder.ids[0] != "approved" {
		t.Fatalf("recorded usage IDs %v, want [approved]", recorder.ids)
	}
	if got := context_mgmt.NewHeuristicCounter().CountTokens(got); got > contextTotalBudgetTokens {
		t.Fatalf("context used %d heuristic tokens, budget is %d", got, contextTotalBudgetTokens)
	}
}

func TestRunRecordsDetailedMemoryRecallAndFlushesUsage(t *testing.T) {
	project := contextSourceStub{{ID: "approved", Source: "memory", Category: "decision", Title: "Parser rule", Content: "Use a deterministic parser", State: "approved"}}
	recorder := &accessRecorderStub{}
	retriever := newMemoryContextRetriever(project, contextSourceStub{}, recorder)
	result, provider, _ := runWithContextRetriever(t, retriever)

	if result == nil || result.Lineage == nil {
		t.Fatal("Run returned no lineage")
	}
	if len(provider.requests) != 1 || !strings.Contains(provider.requests[0].Prompt, "Parser rule") {
		t.Fatalf("run prompt did not include approved memory: %#v", provider.requests)
	}
	found := false
	for _, event := range result.Lineage.MemoryRecallEvents {
		if event.Event == "memory_recalled" && len(event.IDs) == 1 && event.IDs[0] == "approved" && len(event.Scores) == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("lineage has no detailed memory_recalled event: %#v", result.Lineage.MemoryRecallEvents)
	}
	if len(recorder.ids) != 1 || recorder.ids[0] != "approved" {
		t.Fatalf("RecordUsed batch at Run close = %v, want [approved]", recorder.ids)
	}
}

func TestRunRecordsMemoryRecallFailureAndContinues(t *testing.T) {
	retriever := newMemoryContextRetriever(failingContextSource{}, contextSourceStub{}, nil)
	result, provider, _ := runWithContextRetriever(t, retriever)

	if result == nil || result.Lineage == nil {
		t.Fatal("Run returned no lineage")
	}
	if len(provider.requests) != 1 || !strings.Contains(provider.requests[0].Prompt, "source unavailable") {
		t.Fatalf("run did not continue with an explicit recall warning: %#v", provider.requests)
	}
	for _, event := range result.Lineage.MemoryRecallEvents {
		if event.Event == "memory_recall_failed" && strings.Contains(event.Reason, "source unavailable") {
			return
		}
	}
	t.Fatalf("lineage has no memory_recall_failed event: %#v", result.Lineage.MemoryRecallEvents)
}

func TestRunRecordsMemoryUsageWriteFailure(t *testing.T) {
	project := contextSourceStub{{ID: "approved", Source: "memory", Category: "decision", Title: "Parser rule", Content: "Use a deterministic parser", State: "approved"}}
	recorder := &accessRecorderStub{err: errors.New("database locked")}
	retriever := newMemoryContextRetriever(project, contextSourceStub{}, recorder)
	result, _, sink := runWithContextRetriever(t, retriever)

	if result == nil || result.Lineage == nil {
		t.Fatal("Run returned no lineage")
	}
	found := false
	for _, event := range result.Lineage.MemoryRecallEvents {
		if event.Event == "memory_access_record_failed" && strings.Contains(event.Reason, "database locked") {
			found = true
		}
	}
	if !found {
		t.Fatalf("lineage omitted usage-write warning: %#v", result.Lineage.MemoryRecallEvents)
	}
	persisted, err := sink.Load(context.Background(), result.Lineage.ID)
	if err != nil {
		t.Fatalf("load lineage: %v", err)
	}
	if persisted == nil || len(persisted.MemoryRecallEvents) == 0 || persisted.MemoryRecallEvents[len(persisted.MemoryRecallEvents)-1].Event != "memory_access_record_failed" {
		t.Fatalf("persisted lineage omitted usage-write warning: %#v", persisted)
	}
}
