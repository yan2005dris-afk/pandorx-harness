package sqlite_test

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func newTestRun(t *testing.T, key string) *project.ExecutionRun {
	t.Helper()
	id, err := project.NewRunID()
	if err != nil {
		t.Fatalf("new run id: %v", err)
	}
	return &project.ExecutionRun{
		ID: id,
		Task: project.FrozenTask{
			Slug: "task-a", Representation: project.TaskRepresentationSQLite,
			Revision: 3, Status: "progress", PlanHash: "sha256:plan-a",
		},
		Authorization: project.Authorization{
			Basis: project.AuthorizationBasisApproval, ApprovalID: "ap_1",
			Scope: "project", Source: "delegation", Reason: "allowed",
		},
		IdempotencyKey: key,
		RequestHash:    "sha256:request-a",
	}
}

func openRunRepository(t *testing.T, path string) *projectsqlite.ExecutionRunRepositorySQLite {
	t.Helper()
	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return projectsqlite.NewExecutionRunRepositorySQLite(db.DB)
}

func TestExecutionRunCreateIsIdempotent(t *testing.T) {
	ctx := context.Background()
	repo := openRunRepository(t, filepath.Join(t.TempDir(), "runs.db"))

	first := newTestRun(t, "key-1")
	stored, created, err := repo.Create(ctx, first)
	if err != nil || !created || stored.ID != first.ID || stored.State != project.RunStateAuthorized || stored.Generation != 0 {
		t.Fatalf("create: stored=%+v created=%v err=%v", stored, created, err)
	}

	// Replaying the same key and request returns the stored run.
	replay := newTestRun(t, "key-1")
	replay.Task, replay.Authorization, replay.RequestHash = first.Task, first.Authorization, first.RequestHash
	if stored, created, err := repo.Create(ctx, replay); err != nil || created || stored.ID != first.ID {
		t.Fatalf("replay: created=%v id=%s err=%v", created, stored.ID, err)
	}

	// The same key with another request hash is a typed conflict.
	conflict := newTestRun(t, "key-1")
	conflict.Task, conflict.Authorization = first.Task, first.Authorization
	conflict.RequestHash = "sha256:request-b"
	if _, _, err := repo.Create(ctx, conflict); !errors.Is(err, delegate_jobs.ErrRunIdempotencyConflict) {
		t.Fatalf("conflicting hash err = %v, want ErrRunIdempotencyConflict", err)
	}

	other := newTestRun(t, "key-2")
	other.Task, other.Authorization = first.Task, first.Authorization
	if _, _, err := repo.Create(ctx, other); !errors.Is(err, delegate_jobs.ErrRunApprovalConflict) {
		t.Fatalf("duplicate approval err = %v, want ErrRunApprovalConflict", err)
	}
}

func TestExecutionRunListAllNewestFirst(t *testing.T) {
	ctx := context.Background()
	repo := openRunRepository(t, filepath.Join(t.TempDir(), "runs.db"))
	older := newTestRun(t, "key-older")
	older.Authorization = project.Authorization{Basis: project.AuthorizationBasisLegacyTaskStatus, Reason: "test"}
	older.CreatedAt = time.Now().Add(-time.Minute).UTC()
	newer := newTestRun(t, "key-newer")
	newer.Authorization = older.Authorization
	newer.CreatedAt = time.Now().UTC()
	for _, run := range []*project.ExecutionRun{older, newer} {
		if _, _, err := repo.Create(ctx, run); err != nil {
			t.Fatalf("create %s: %v", run.ID, err)
		}
	}
	all, err := repo.ListAll(ctx)
	if err != nil || len(all) != 2 || all[0].ID != newer.ID || all[1].ID != older.ID {
		t.Fatalf("ListAll = %+v, %v; want the newest run first", all, err)
	}
}

func TestExecutionRunTransitionCAS(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "runs.db")
	repo := openRunRepository(t, path)
	created, _, err := repo.Create(ctx, newTestRun(t, "key-1"))
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// A transition to the current state verifies generation without incrementing.
	noop, err := repo.Transition(ctx, created.ID, project.RunStateAuthorized, 0, project.RunStateAuthorized, time.Now().UTC())
	if err != nil || noop.Generation != 0 || noop.State != project.RunStateAuthorized {
		t.Fatalf("no-op transition changed the row: %+v err=%v", noop, err)
	}

	// Two connections race the same CAS: exactly one increments the generation.
	other := openRunRepository(t, path)
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, r := range []*projectsqlite.ExecutionRunRepositorySQLite{repo, other} {
		wg.Add(1)
		go func(r *projectsqlite.ExecutionRunRepositorySQLite) {
			defer wg.Done()
			<-start
			_, err := r.Transition(ctx, created.ID, project.RunStateAuthorized, 0, project.RunStateDispatched, time.Now().UTC())
			results <- err
		}(r)
	}
	close(start)
	wg.Wait()
	close(results)
	winners, losers := 0, 0
	for err := range results {
		switch {
		case err == nil:
			winners++
		case errors.Is(err, delegate_jobs.ErrRunGenerationConflict):
			losers++
		default:
			t.Fatalf("unexpected race error: %v", err)
		}
	}
	if winners != 1 || losers != 1 {
		t.Fatalf("winners=%d losers=%d, want 1 and 1", winners, losers)
	}
	if final, err := repo.Get(ctx, created.ID); err != nil || final.State != project.RunStateDispatched || final.Generation != 1 {
		t.Fatalf("final = %+v err=%v, want dispatched at generation 1", final, err)
	}
}
