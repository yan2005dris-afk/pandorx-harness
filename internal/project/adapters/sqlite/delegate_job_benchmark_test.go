package sqlite_test

import (
	"context"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// BenchmarkJobEventSubscription is the A50 baseline of the subscription data
// path (not of a whole worker process): one page-at-a-time read of 1000
// durable events of one Job from a cursor, the exact query the broker serves.
func BenchmarkJobEventSubscription(b *testing.B) {
	db, err := platsqlite.Open(b.TempDir() + "/bench.db")
	if err != nil {
		b.Fatalf("open: %v", err)
	}
	defer func() { _ = db.Close() }()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	if err := repo.Enqueue(ctx, &project.DelegateJob{ID: "job-bench", Role: "implementer", Provider: "mock", Model: "m", Task: "t"}); err != nil {
		b.Fatalf("enqueue: %v", err)
	}
	// The durable event feed is the subscription source; the fixture writes it
	// directly so the benchmark measures reading, not scheduling. The enqueue
	// event is the starting cursor: exactly 1000 events are seeded after it.
	created, err := repo.ListJobEvents(ctx, "job-bench", 0, 10)
	if err != nil || len(created) == 0 {
		b.Fatalf("read the enqueue event: %v", err)
	}
	start := created[len(created)-1].Cursor
	now := time.Now().UTC()
	for i := 0; i < 1000; i++ {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO delegation_group_events (group_id, kind, job_id, from_state, state, actor, cause_code, created_at)
			 VALUES ('', 'job_state', 'job-bench', 'queued', 'running', 'worker', 'bench', ?)`, now); err != nil {
			b.Fatalf("seed event %d: %v", i, err)
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cursor := start
		read := 0
		for {
			events, err := repo.ListJobEvents(ctx, "job-bench", cursor, 100)
			if err != nil {
				b.Fatalf("list events: %v", err)
			}
			if len(events) == 0 {
				break
			}
			read += len(events)
			cursor = events[len(events)-1].Cursor
		}
		if read != 1000 {
			b.Fatalf("read %d events, want 1000", read)
		}
	}
}
