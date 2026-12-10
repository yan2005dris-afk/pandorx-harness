package orchestrator_test

import (
	"context"
	"testing"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/adapters/orchestrator"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/worklog"
)

// TestRecordWorkAddsAnEntryToTheWorkLog pins that the recorder the
// orchestrator holds reaches the memory of the project, with the values it
// was given.
func TestRecordWorkAddsAnEntryToTheWorkLog(t *testing.T) {
	repo := newRepository(t)
	ctx := context.Background()

	recorder := orchestrator.NewWorkRecorder(repo)
	err := recorder.RecordWork(ctx,
		string(project.WorkKindTask),
		"add the /ping endpoint",
		"the endpoint answers with pong",
		string(project.WorkStatusOpen),
		[]string{"cmd/pandorx/main.go"},
	)
	if err != nil {
		t.Fatalf("RecordWork: %v", err)
	}

	entries, err := worklog.NewService(repo).Latest(ctx, project.WorkKindTask, 10)
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	entry := entries[0]
	if entry.Kind != project.WorkKindTask {
		t.Fatalf("kind = %q", entry.Kind)
	}
	if entry.Title != "add the /ping endpoint" {
		t.Fatalf("title = %q", entry.Title)
	}
	if entry.Body != "the endpoint answers with pong" {
		t.Fatalf("body = %q", entry.Body)
	}
	if entry.Status != project.WorkStatusOpen {
		t.Fatalf("status = %q", entry.Status)
	}
	if len(entry.Files) != 1 || entry.Files[0] != "cmd/pandorx/main.go" {
		t.Fatalf("files = %v", entry.Files)
	}
}

// TestRecordWorkRejectsAnEmptyKind pins that the recorder does not accept a
// work entry it cannot classify: the log validates the kind of every entry.
func TestRecordWorkRejectsAnEmptyKind(t *testing.T) {
	repo := newRepository(t)

	recorder := orchestrator.NewWorkRecorder(repo)
	err := recorder.RecordWork(context.Background(), "", "a work", "", string(project.WorkStatusOpen), nil)
	if err == nil {
		t.Fatal("expected an error for an entry with no kind")
	}
}
