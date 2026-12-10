package sqlite_test

import (
	"context"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	"path/filepath"
	"testing"
)

func openTemp(t *testing.T) *orchsqlite.BoltSink {
	t.Helper()
	dir := t.TempDir()
	s, err := orchsqlite.Open(filepath.Join(dir, "pandorx.db"))
	if err != nil {
		t.Fatalf("orchsqlite.Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestBoltSinkSaveAndLoadRoundTrip(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	l := orchestration.NewLineage("lin-1", "f", "task")
	if err := s.Save(ctx, l); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := s.Load(ctx, "lin-1")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got == nil {
		t.Fatal("expected lineage, got nil")
	}
	if got.ID != "lin-1" || got.FlowName != "f" || got.Task != "task" {
		t.Fatalf("round trip mismatch: %+v", got)
	}
}

func TestBoltSinkLoadMissingReturnsNilNil(t *testing.T) {
	s := openTemp(t)
	got, err := s.Load(context.Background(), "nope")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got != nil {
		t.Fatalf("expected nil for missing id, got %+v", got)
	}
}

func TestBoltSinkOverwritePreservesLatest(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	l := orchestration.NewLineage("lin-1", "f", "task")
	if err := s.Save(ctx, l); err != nil {
		t.Fatal(err)
	}
	if err := l.Transition(sdomain.StateImplementing); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(ctx, l); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load(ctx, "lin-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.State != sdomain.StateImplementing {
		t.Fatalf("state = %q want implementing", got.State)
	}
}

func TestBoltSinkListReturnsIDs(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	for _, id := range []string{"a", "b", "c"} {
		if err := s.Save(ctx, orchestration.NewLineage(id, "f", "t")); err != nil {
			t.Fatal(err)
		}
	}
	ids, err := s.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(ids) != 3 {
		t.Fatalf("expected 3 ids, got %d (%v)", len(ids), ids)
	}
	want := map[string]bool{"a": true, "b": true, "c": true}
	for _, id := range ids {
		if !want[id] {
			t.Fatalf("unexpected id %q in list", id)
		}
	}
}

func TestBoltSinkConcurrentSaves(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	done := make(chan struct{})
	for i := 0; i < 5; i++ {
		id := string(rune('a' + i))
		go func(id string) {
			if err := s.Save(ctx, orchestration.NewLineage(id, "f", "t")); err != nil {
				t.Errorf("Save %s: %v", id, err)
			}
			done <- struct{}{}
		}(id)
	}
	for i := 0; i < 5; i++ {
		<-done
	}
	ids, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 5 {
		t.Fatalf("expected 5 ids, got %d", len(ids))
	}
}

func TestBoltSinkCloseIdempotent(t *testing.T) {
	dir := t.TempDir()
	s, err := orchsqlite.Open(filepath.Join(dir, "pandorx.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}
