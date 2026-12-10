package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/trace"
	platformsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestSpanStoreSQLiteRecordAndList(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "pandorx.db")
	db, err := platformsqlite.Open(dbPath, platformsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	store := NewSpanStoreSQLite(db)
	root, err := store.RecordSpan(context.Background(), trace.AgentSpan{
		TraceID:   "trace-abc",
		SpanID:    "span-root",
		SpanKind:  trace.SpanKindAgent,
		Name:      "implementer:subtask-1",
		Status:    trace.SpanStatusOK,
		InputText: "Bearer secret_token_123",
	})
	if err != nil {
		t.Fatalf("RecordSpan root: %v", err)
	}
	if root.Seq == 0 {
		t.Fatal("expected non-zero seq")
	}

	_, err = store.RecordSpan(context.Background(), trace.AgentSpan{
		TraceID:      "trace-abc",
		SpanID:       "span-tool-1",
		ParentSpanID: "span-root",
		SpanKind:     trace.SpanKindTool,
		Name:         "tool:bash",
		Status:       trace.SpanStatusOK,
		Summary:      "go test ./...",
		DurationMS:   120,
	})
	if err != nil {
		t.Fatalf("RecordSpan child: %v", err)
	}

	spans, err := store.ListSpansByTrace(context.Background(), "trace-abc")
	if err != nil {
		t.Fatalf("ListSpansByTrace: %v", err)
	}
	if len(spans) != 2 {
		t.Fatalf("expected 2 spans, got %d", len(spans))
	}
	if spans[0].SpanID != "span-root" || spans[1].ParentSpanID != "span-root" {
		t.Fatalf("unexpected span hierarchy: %+v", spans)
	}
	if spans[0].InputText == "Bearer secret_token_123" {
		t.Fatal("expected secret token to be redacted before storage")
	}
}
