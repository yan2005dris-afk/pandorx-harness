package send_message_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	chatsqlite "github.com/yan2005dris-afk/pandorx/internal/chat/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/chat/app/compact_context"
	"github.com/yan2005dris-afk/pandorx/internal/chat/app/send_message"
	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/recall"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

type fakeRunner struct {
	got    run_flow.RunFlowRequest
	result *run_flow.RunFlowResult
	err    error
	called int
}

type fakeRecall struct {
	result     recall.Result
	err        error
	query      string
	budget     int
	recordUsed [][]recall.Used
	recordErr  error
}

func (f *fakeRecall) Recall(_ context.Context, query string, budget int, _ recall.Options) (recall.Result, error) {
	f.query, f.budget = query, budget
	return f.result, f.err
}

func (f *fakeRecall) RecordUsed(_ context.Context, used []recall.Used) error {
	f.recordUsed = append(f.recordUsed, append([]recall.Used(nil), used...))
	return f.recordErr
}

func (f *fakeRunner) Run(ctx context.Context, req run_flow.RunFlowRequest) (*run_flow.RunFlowResult, error) {
	f.called++
	f.got = req
	if f.err != nil {
		return nil, f.err
	}
	return f.result, nil
}

func newServiceWithRunner(t *testing.T) (*send_message.Service, *chatsqlite.ChatRepositorySQLite, *orchsqlite.BoltSink, *fakeRunner) {
	t.Helper()
	dir := t.TempDir()
	sink, err := orchsqlite.Open(filepath.Join(dir, "pandorx.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sink.Close() })
	repo := chatsqlite.NewChatRepositorySQLite(sink.DB())
	runner := &fakeRunner{}
	return send_message.NewService(repo, runner), repo, sink, runner
}

func TestServiceSendPersistenceOnly(t *testing.T) {
	svc, repo, _, _ := newServiceWithRunner(t)
	ctx := context.Background()

	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "s1", WorkspaceDir: "/tmp/work"}); err != nil {
		t.Fatal(err)
	}

	res, err := svc.Send(ctx, send_message.SendRequest{SessionID: "s1", Content: "hola", TaskID: "task-42"})
	if err != nil {
		t.Fatal(err)
	}
	if res.User.Role != chat.ChatRoleUser {
		t.Fatalf("user role = %q", res.User.Role)
	}
	if res.Assistant.Role != chat.ChatRoleAssistant {
		t.Fatalf("assistant role = %q", res.Assistant.Role)
	}
	if res.Assistant.LineageID != "" {
		t.Fatalf("persistence-only should not produce a lineage id, got %q", res.Assistant.LineageID)
	}
	if res.User.TaskID != "task-42" || res.Assistant.TaskID != "task-42" {
		t.Fatalf("task identity = %q/%q, want task-42", res.User.TaskID, res.Assistant.TaskID)
	}

	msgs, _ := svc.ListMessages(ctx, "s1", 0)
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages (user + ack), got %d: %+v", len(msgs), msgs)
	}
	for _, msg := range msgs {
		if msg.TaskID != "task-42" {
			t.Fatalf("persisted task identity = %q, want task-42", msg.TaskID)
		}
	}
}

func TestServiceSendInvokesRunnerAndStoresLineageID(t *testing.T) {
	svc, repo, sink, runner := newServiceWithRunner(t)
	ctx := context.Background()

	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "s1", WorkspaceDir: "/tmp/work"}); err != nil {
		t.Fatal(err)
	}

	lineage := orchestration.NewLineage("lin-1", "f", "task")
	_ = lineage.AppendStep(&orchestration.StepRecord{
		Schema:     orchestration.SchemaStepRecord,
		StepID:     "s1",
		LineageID:  "lin-1",
		Sequence:   0,
		Kind:       orchestration.StepKindOrchestrator,
		Provider:   "mock",
		Model:      "mock-default",
		PromptHash: governance.HashString("p"),
		OutputHash: governance.HashString("o"),
		Output:     "the plan",
		StartedAt:  lineage.StartedAt,
	})
	lineage.Transition(sdomain.StateApproved)
	runner.result = &run_flow.RunFlowResult{
		Lineage:       lineage,
		StepsExecuted: 1,
		TerminalState: sdomain.StateApproved,
	}

	flowPath := filepath.Join(t.TempDir(), "flow.yaml")
	if err := writeFlow(t, flowPath); err != nil {
		t.Fatal(err)
	}

	res, err := svc.Send(ctx, send_message.SendRequest{
		SessionID:    "s1",
		Content:      "build me a thing",
		FlowPath:     flowPath,
		WorkspaceDir: "/tmp/work",
		Providers:    []run_flow.Provider{},
		Sink:         sink,
		RoleAssignments: governance.RoleAssignments{
			DirectFulfillment: true,
		},
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if runner.called != 1 {
		t.Fatalf("runner called = %d, want 1", runner.called)
	}
	if runner.got.DirectFulfillment != true {
		t.Fatalf("runner.DirectFulfillment = %v, want true", runner.got.DirectFulfillment)
	}
	if runner.got.Task != "build me a thing" {
		t.Fatalf("runner.Task = %q", runner.got.Task)
	}
	if res.Assistant.LineageID != "lin-1" {
		t.Fatalf("assistant.LineageID = %q, want lin-1", res.Assistant.LineageID)
	}
	if !strings.Contains(res.Assistant.Content, "lin-1") {
		t.Fatalf("assistant summary missing lineage id: %q", res.Assistant.Content)
	}
}

func TestServiceSendInjectsRecalledMemoryAndRecordsUse(t *testing.T) {
	svc, repo, sink, runner := newServiceWithRunner(t)
	ctx := context.Background()
	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "s1", WorkspaceDir: "/tmp/work"}); err != nil {
		t.Fatal(err)
	}
	lineage := orchestration.NewLineage("lin-recall", "f", "task")
	lineage.Transition(sdomain.StateApproved)
	runner.result = &run_flow.RunFlowResult{Lineage: lineage, TerminalState: sdomain.StateApproved}
	flowPath := filepath.Join(t.TempDir(), "flow.yaml")
	if err := writeFlow(t, flowPath); err != nil {
		t.Fatal(err)
	}
	memory := &fakeRecall{result: recall.Result{
		Context: "## Deployment\nUse rolling releases.",
		Used:    []recall.Used{{ID: "mem-1", Score: 0.92}},
	}}
	svc = send_message.NewService(repo, runner, memory)

	res, err := svc.Send(ctx, send_message.SendRequest{
		SessionID: "s1", Content: "deploy safely", FlowPath: flowPath,
		WorkspaceDir: "/tmp/work", Sink: sink,
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if memory.query != "deploy safely" || memory.budget <= 0 {
		t.Fatalf("Recall(query, budget) = %q, %d", memory.query, memory.budget)
	}
	if runner.got.Task == "deploy safely" || !strings.Contains(runner.got.Task, run_flow.MemoryHookHeader) || !strings.Contains(runner.got.Task, "Use rolling releases.") {
		t.Fatalf("runner task did not include recalled context: %q", runner.got.Task)
	}
	if len(memory.recordUsed) != 1 || len(memory.recordUsed[0]) != 1 || memory.recordUsed[0][0].ID != "mem-1" {
		t.Fatalf("RecordUsed calls = %#v", memory.recordUsed)
	}
	if res.Lineage == nil || len(res.Lineage.MemoryRecallEvents) != 1 {
		t.Fatalf("lineage recall events = %#v, want one event", res.Lineage)
	}
	event := res.Lineage.MemoryRecallEvents[0]
	if event.Event != "memory_recalled" || len(event.IDs) != 1 || event.IDs[0] != "mem-1" || len(event.Scores) != 1 || event.Scores[0] != 0.92 {
		t.Fatalf("lineage recall event = %#v", event)
	}
	persisted, err := sink.Load(ctx, "lin-recall")
	if err != nil {
		t.Fatalf("load persisted lineage: %v", err)
	}
	if persisted == nil || len(persisted.MemoryRecallEvents) != 1 || persisted.MemoryRecallEvents[0].IDs[0] != "mem-1" {
		t.Fatalf("persisted recall event = %#v", persisted)
	}
}

func TestServiceSendContinuesWithExplicitNoticeWhenRecallFails(t *testing.T) {
	svc, repo, sink, runner := newServiceWithRunner(t)
	ctx := context.Background()
	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "s1", WorkspaceDir: "/tmp/work"}); err != nil {
		t.Fatal(err)
	}
	lineage := orchestration.NewLineage("lin-recall-error", "f", "task")
	lineage.Transition(sdomain.StateApproved)
	runner.result = &run_flow.RunFlowResult{Lineage: lineage, TerminalState: sdomain.StateApproved}
	flowPath := filepath.Join(t.TempDir(), "flow.yaml")
	if err := writeFlow(t, flowPath); err != nil {
		t.Fatal(err)
	}
	svc = send_message.NewService(repo, runner, &fakeRecall{err: errors.New("database unavailable")})
	res, err := svc.Send(ctx, send_message.SendRequest{SessionID: "s1", Content: "deploy safely", FlowPath: flowPath, Sink: sink})
	if err != nil {
		t.Fatalf("Send should continue after recall failure: %v", err)
	}
	if !strings.Contains(runner.got.Task, "Project memory recall is unavailable: database unavailable") {
		t.Fatalf("runner task missing recall failure notice: %q", runner.got.Task)
	}
	if res.Lineage == nil || len(res.Lineage.MemoryRecallEvents) != 1 {
		t.Fatalf("lineage recall events = %#v, want one event", res.Lineage)
	}
	event := res.Lineage.MemoryRecallEvents[0]
	if event.Event != "memory_recall_failed" || event.Reason != "Project memory recall is unavailable: database unavailable" {
		t.Fatalf("lineage recall failure event = %#v", event)
	}
}

func TestServiceSendRecordsRecallNoticeInLineage(t *testing.T) {
	svc, repo, sink, runner := newServiceWithRunner(t)
	ctx := context.Background()
	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "s1", WorkspaceDir: "/tmp/work"}); err != nil {
		t.Fatal(err)
	}
	lineage := orchestration.NewLineage("lin-recall-notice", "f", "task")
	lineage.Transition(sdomain.StateApproved)
	runner.result = &run_flow.RunFlowResult{Lineage: lineage, TerminalState: sdomain.StateApproved}
	flowPath := filepath.Join(t.TempDir(), "flow.yaml")
	if err := writeFlow(t, flowPath); err != nil {
		t.Fatal(err)
	}
	const notice = "Project memory recall failed: database locked"
	svc = send_message.NewService(repo, runner, &fakeRecall{result: recall.Result{Notice: notice}})
	res, err := svc.Send(ctx, send_message.SendRequest{SessionID: "s1", Content: "deploy safely", FlowPath: flowPath, Sink: sink})
	if err != nil {
		t.Fatalf("Send should continue after recall notice: %v", err)
	}
	if !strings.Contains(runner.got.Task, notice) {
		t.Fatalf("runner task missing recall notice: %q", runner.got.Task)
	}
	if res.Lineage == nil || len(res.Lineage.MemoryRecallEvents) != 1 {
		t.Fatalf("lineage recall events = %#v, want one event", res.Lineage)
	}
	event := res.Lineage.MemoryRecallEvents[0]
	if event.Event != "memory_recall_failed" || event.Reason != notice {
		t.Fatalf("lineage recall event = %#v", event)
	}
}

func TestServiceSendRecordsUsageWriteFailureInLineage(t *testing.T) {
	svc, repo, sink, runner := newServiceWithRunner(t)
	ctx := context.Background()
	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "s1", WorkspaceDir: "/tmp/work"}); err != nil {
		t.Fatal(err)
	}
	lineage := orchestration.NewLineage("lin-recall-write-failure", "f", "task")
	lineage.Transition(sdomain.StateApproved)
	runner.result = &run_flow.RunFlowResult{Lineage: lineage, TerminalState: sdomain.StateApproved}
	flowPath := filepath.Join(t.TempDir(), "flow.yaml")
	if err := writeFlow(t, flowPath); err != nil {
		t.Fatal(err)
	}
	const failure = "database locked"
	memory := &fakeRecall{
		result:    recall.Result{Context: "## Deploy\nUse a staged rollout.", Used: []recall.Used{{ID: "mem-1", Score: 0.8}}},
		recordErr: errors.New(failure),
	}
	svc = send_message.NewService(repo, runner, memory)
	res, err := svc.Send(ctx, send_message.SendRequest{SessionID: "s1", Content: "deploy", FlowPath: flowPath, Sink: sink})
	if err != nil {
		t.Fatalf("usage write failure must not fail chat: %v", err)
	}
	if res.Lineage == nil {
		t.Fatal("Send returned no lineage")
	}
	found := false
	for _, event := range res.Lineage.MemoryRecallEvents {
		if event.Event == "memory_access_record_failed" && event.Reason == failure {
			found = true
		}
	}
	if !found {
		t.Fatalf("lineage omitted usage-write warning: %#v", res.Lineage.MemoryRecallEvents)
	}
	persisted, err := sink.Load(ctx, lineage.ID)
	if err != nil {
		t.Fatalf("load persisted lineage: %v", err)
	}
	if persisted == nil || len(persisted.MemoryRecallEvents) == 0 || persisted.MemoryRecallEvents[len(persisted.MemoryRecallEvents)-1].Event != "memory_access_record_failed" {
		t.Fatalf("persisted lineage omitted usage-write warning: %#v", persisted)
	}
}

func TestServiceSendSurfacesRunnerError(t *testing.T) {
	svc, repo, sink, runner := newServiceWithRunner(t)
	ctx := context.Background()
	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "s1", WorkspaceDir: "/tmp/work"}); err != nil {
		t.Fatal(err)
	}
	runner.err = errors.New("provider exploded")

	flowPath := filepath.Join(t.TempDir(), "flow.yaml")
	if err := writeFlow(t, flowPath); err != nil {
		t.Fatal(err)
	}

	res, err := svc.Send(ctx, send_message.SendRequest{
		SessionID:    "s1",
		Content:      "go",
		FlowPath:     flowPath,
		WorkspaceDir: "/tmp/work",
		Providers:    []run_flow.Provider{},
		Sink:         sink,
	})
	if err == nil || !strings.Contains(err.Error(), "provider exploded") {
		t.Fatalf("expected runner error to surface, got %v", err)
	}
	if res == nil {
		t.Fatalf("expected partial SendResult even on error")
	}
	if !strings.Contains(res.Assistant.Content, "provider exploded") {
		t.Fatalf("assistant should mention the failure, got %q", res.Assistant.Content)
	}
}

func TestServiceSaveMessageWithProvenance(t *testing.T) {
	svc, repo, _, _ := newServiceWithRunner(t)
	ctx := context.Background()

	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "s1", WorkspaceDir: "/tmp/work"}); err != nil {
		t.Fatal(err)
	}

	msg := &chat.ChatMessage{
		ID:         "cm_with_provenance",
		SessionID:  "s1",
		Role:       chat.ChatRoleAssistant,
		Content:    "answer",
		TaskID:     "task-7",
		LineageID:  "lin-7",
		Provider:   "claude",
		Model:      "claude-sonnet",
		TokensIn:   12,
		TokensOut:  34,
		CostUSD:    0.25,
		DurationMs: 987,
	}
	if err := svc.SaveMessage(ctx, msg); err != nil {
		t.Fatalf("SaveMessage: %v", err)
	}

	msgs, err := svc.ListMessages(ctx, "s1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 {
		t.Fatalf("len = %d, want 1", len(msgs))
	}
	got := msgs[0]
	if got.Provider != "claude" || got.Model != "claude-sonnet" {
		t.Fatalf("provider/model = %q/%q, want claude/claude-sonnet", got.Provider, got.Model)
	}
	if got.TokensIn != 12 || got.TokensOut != 34 {
		t.Fatalf("tokens = %d/%d, want 12/34", got.TokensIn, got.TokensOut)
	}
	if got.CostUSD != 0.25 || got.DurationMs != 987 {
		t.Fatalf("cost/duration = %v/%d, want 0.25/987", got.CostUSD, got.DurationMs)
	}
	if got.TaskID != "task-7" || got.LineageID != "lin-7" {
		t.Fatalf("identity = %q/%q, want task-7/lin-7", got.TaskID, got.LineageID)
	}
}

func TestServiceSendManualCompact(t *testing.T) {
	svc, repo, _, runner := newServiceWithRunner(t)
	ctx := context.Background()
	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "s1", WorkspaceDir: "/tmp/work"}); err != nil {
		t.Fatal(err)
	}
	save := func(m *chat.ChatMessage) {
		if err := svc.SaveMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	save(&chat.ChatMessage{ID: "old1", SessionID: "s1", Role: chat.ChatRoleUser, Content: "previous question", TokensIn: 50, TokensOut: 10})
	save(&chat.ChatMessage{ID: "old2", SessionID: "s1", Role: chat.ChatRoleAssistant, Content: strings.Repeat("verbose ", 800), TokensIn: 50000, TokensOut: 20000})

	var gotEvent string
	res, err := svc.Send(ctx, send_message.SendRequest{
		SessionID: "s1", Content: "/compact",
		OnCompaction: func(r compact_context.CompactionResult) { gotEvent = r.Event.Kind },
	})
	if err != nil {
		t.Fatalf("Send /compact: %v", err)
	}
	if !res.Compacted || gotEvent != compact_context.CompactionTriggered || runner.called != 0 {
		t.Fatalf("Compacted=%v event=%q runner=%d", res.Compacted, gotEvent, runner.called)
	}

	msgs, _ := svc.ListMessages(ctx, "s1", 0)
	view := compact_context.EffectiveMessages(msgs)
	ids := map[string]bool{}
	for _, m := range view {
		ids[m.ID] = true
	}
	if !ids[res.Compaction.Artifact.ID] || ids["old2"] {
		t.Fatalf("replay view = %+v, want the artifact and not the compacted range", view)
	}
}

func TestServiceSendAutoCompactsAtThreshold(t *testing.T) {
	svc, repo, _, _ := newServiceWithRunner(t)
	ctx := context.Background()
	if err := repo.EnsureSession(ctx, &chat.ChatSession{ID: "s1", WorkspaceDir: "/tmp/work"}); err != nil {
		t.Fatal(err)
	}
	// 100000 tokens crosses 70% of 128000 (89600).
	if err := svc.SaveMessage(ctx, &chat.ChatMessage{ID: "old1", SessionID: "s1", Role: chat.ChatRoleUser, Content: "verbose history pdd/tasks/foo.md", TokensIn: 50000, TokensOut: 20000}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveMessage(ctx, &chat.ChatMessage{ID: "old2", SessionID: "s1", Role: chat.ChatRoleAssistant, Content: "intermediate output", TokensIn: 20000, TokensOut: 10000}); err != nil {
		t.Fatal(err)
	}
	var gotEvent string
	res, err := svc.Send(ctx, send_message.SendRequest{
		SessionID:        "s1",
		Content:          "next prompt",
		MaxContextTokens: 128000,
		OnCompaction: func(r compact_context.CompactionResult) {
			gotEvent = r.Event.Kind
		},
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if !res.Compacted {
		t.Fatal("Compacted = false, want true at threshold")
	}
	if gotEvent != compact_context.CompactionTriggered {
		t.Fatalf("event = %q, want %q", gotEvent, compact_context.CompactionTriggered)
	}
	msgs, _ := svc.ListMessages(ctx, "s1", 0)
	found := false
	for _, m := range msgs {
		if strings.Contains(m.Content, "Compacted") {
			found = true
		}
	}
	if !found {
		t.Fatal("compacted summary turn not persisted on auto trigger")
	}
}

func writeFlow(t *testing.T, path string) error {
	t.Helper()
	const yaml = `
name: t-flow
providers:
  - name: mock
    provider: mock
    model: mock-default
steps:
  - name: plan
    role: orchestrator
    provider_ref: mock
    prompt_template: "Plan for: {{task}}"
  - name: code
    role: implementer
    provider_ref: mock
    prompt_template: "Implement: {{previous_output}}"
  - name: review
    role: reviewer
    provider_ref: mock
    prompt_template: "Review lens {{lens}}: {{previous_output}}"
    lenses:
      - specs-contract
      - reuse-cohesion
      - complexity-clarity
      - security-resilience
`
	return os.WriteFile(path, []byte(yaml), 0o644)
}
