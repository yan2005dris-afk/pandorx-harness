package run_flow_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func openLearningsStore(t *testing.T) *projectsqlite.KnowledgeStoreSQLite {
	t.Helper()
	dir := t.TempDir()
	knowledgeDB, err := platsqlite.Open(filepath.Join(dir, "knowledge.db"), platsqlite.ScopeKnowledge)
	if err != nil {
		t.Fatalf("open knowledge db: %v", err)
	}
	projectDB, err := platsqlite.Open(filepath.Join(dir, "project.db"), platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open project db: %v", err)
	}
	t.Cleanup(func() {
		_ = knowledgeDB.Close()
		_ = projectDB.Close()
	})
	return projectsqlite.NewKnowledgeStoreSQLite(knowledgeDB, projectDB)
}

func TestRunDelegatedPersistsApplyLearnings(t *testing.T) {
	worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificacion\n- go test ./... ok\n\n## Aprendizajes\nSQLite in WAL mode requires busy_timeout for concurrent readers.", DurationMs: 10},
	}}
	empty := run_flow.ProviderResponse{Output: "the review", DurationMs: 10}
	reviewer := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{empty, empty, empty, empty, empty}}
	sink := newMemorySink()
	materializer := &delegatedMaterializer{}
	learnings := openLearningsStore(t)

	req := delegatedRequest(worker, reviewer, sink, materializer)
	req.LearningsSink = learnings
	req.LearningsSlug = "feature-x"

	res, err := run_flow.NewService().RunDelegated(context.Background(), req)
	if err != nil {
		t.Fatalf("RunDelegated: %v", err)
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal = %q, want approved", res.TerminalState)
	}

	matches, err := learnings.SearchFree(context.Background(), "busy_timeout WAL readers", 5)
	if err != nil {
		t.Fatalf("SearchFree: %v", err)
	}
	found := false
	for _, match := range matches {
		if strings.Contains(match.Content, "busy_timeout") {
			if match.SourceURL != "pdd/active/feature-x/apply.md" {
				t.Fatalf("SourceURL = %q, want pdd/active/feature-x/apply.md", match.SourceURL)
			}
			found = true
		}
		if strings.Contains(match.Content, "WAL mode") {
			found = true
		}
	}
	if !found {
		t.Fatalf("persisted learnings not searchable, got %v", matches)
	}
}

func TestRunDelegatedWithoutLearningsStaysGreen(t *testing.T) {
	worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificacion\n- go test ./... ok\n\nthe work", DurationMs: 10},
	}}
	empty := run_flow.ProviderResponse{Output: "the review", DurationMs: 10}
	reviewer := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{empty, empty, empty, empty, empty}}
	sink := newMemorySink()
	materializer := &delegatedMaterializer{}
	learnings := openLearningsStore(t)

	req := delegatedRequest(worker, reviewer, sink, materializer)
	req.LearningsSink = learnings
	req.LearningsSlug = "feature-y"

	res, err := run_flow.NewService().RunDelegated(context.Background(), req)
	if err != nil {
		t.Fatalf("RunDelegated: %v", err)
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal = %q, want approved", res.TerminalState)
	}

	matches, err := learnings.SearchFree(context.Background(), "the work", 5)
	if err != nil {
		t.Fatalf("SearchFree: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("expected no persisted learnings, got %v", matches)
	}
	_ = orchestration.SupportedLenses()
}

func TestRunDelegatedReportsAFailingLearningsSink(t *testing.T) {
	worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificacion\n- go test ./... ok\n\n## Aprendizajes\nA learning the sink cannot store.", DurationMs: 10},
	}}
	empty := run_flow.ProviderResponse{Output: "the review", DurationMs: 10}
	reviewer := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{empty, empty, empty, empty, empty}}
	sink := newMemorySink()
	materializer := &delegatedMaterializer{}
	events := &fakeEventSink{}

	req := delegatedRequest(worker, reviewer, sink, materializer)
	req.Events = events
	req.LearningsSink = &fakeLearningsSink{err: errors.New("knowledge db is locked")}
	req.LearningsSlug = "feature-z"

	res, err := run_flow.NewService().RunDelegated(context.Background(), req)
	if err != nil {
		t.Fatalf("RunDelegated: %v", err)
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal = %q, want approved: a failing learnings sink must not fail the flow", res.TerminalState)
	}

	found := false
	for _, event := range events.Events() {
		if strings.Contains(event.Warning, "knowledge db is locked") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected an event carrying the learnings failure, got %+v", events.Events())
	}
}
