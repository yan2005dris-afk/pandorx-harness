package sqlite_test

import (
	"context"
	"strings"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// TestDeduplicationDistinguishesProviderAndModel is S7.6: requests that share
// the task text but differ in provider or model are different jobs, and an
// equivalent request still recovers the existing one.
func TestDeduplicationDistinguishesProviderAndModel(t *testing.T) {
	path := newTestDBPath(t)
	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()

	base := &project.DelegateJob{
		ID: "job-a", Role: "implementer", Provider: "claude", Model: "sonnet",
		Task: "same task", TicketID: "issue-1",
	}
	if err := repo.Enqueue(ctx, base); err != nil {
		t.Fatal(err)
	}
	other := &project.DelegateJob{
		ID: "job-b", Role: "implementer", Provider: "gemini", Model: "flash",
		Task: "same task", TicketID: "issue-1",
	}
	if err := repo.Enqueue(ctx, other); err != nil {
		t.Fatal(err)
	}
	if other.ID != "job-b" {
		t.Fatalf("a different provider/model was deduplicated into %q", other.ID)
	}
	same := &project.DelegateJob{
		ID: "job-c", Role: "implementer", Provider: "claude", Model: "sonnet",
		Task: "same task", TicketID: "issue-1",
	}
	if err := repo.Enqueue(ctx, same); err != nil {
		t.Fatal(err)
	}
	if same.ID != "job-a" {
		t.Fatalf("an equivalent request did not recover job-a: %q", same.ID)
	}
}

// TestIdempotencyKeyIsUniqueInSQLite is S5.2: the schema, not the application
// check, rejects a duplicated non-empty key.
func TestIdempotencyKeyIsUniqueInSQLite(t *testing.T) {
	path := newTestDBPath(t)
	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	if err := repo.Enqueue(ctx, &project.DelegateJob{
		ID: "job-1", Role: "r", Provider: "p", Model: "m", Task: "t", IdempotencyKey: "key-1",
	}); err != nil {
		t.Fatal(err)
	}
	_, err = db.DB.ExecContext(ctx, `
		INSERT INTO delegation_jobs (id, seq, role, provider, model, task, created_at, idempotency_key)
		VALUES ('job-2', 99, 'r', 'p', 'm', 't', ?, 'key-1')`, time.Now().UTC())
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "unique") {
		t.Fatalf("duplicate key insert = %v, want a UNIQUE violation", err)
	}
}

// TestDuplicateIdempotencyKeysAbortMigration is S5.1/S6.7: a legacy database
// with duplicated keys is reported, not silently rewritten.
func TestDuplicateIdempotencyKeysAbortMigration(t *testing.T) {
	path := newTestDBPath(t)
	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB.Exec("DROP INDEX idx_delegation_jobs_idempotency_unique"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for i, id := range []string{"dup-1", "dup-2"} {
		if _, err := db.DB.Exec(`
			INSERT INTO delegation_jobs (id, seq, role, provider, model, task, created_at, idempotency_key)
			VALUES (?, ?, 'r', 'p', 'm', 't', ?, 'dup-key')`, id, 100+i, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := platsqlite.Open(path); err == nil || !strings.Contains(err.Error(), "duplicated idempotency_key") {
		t.Fatalf("open with duplicated keys = %v, want the duplicate report", err)
	}
}

// TestBudgetLinesAreDurableAndPartOfTheFingerprint is S4/S7: the cap survives
// and a request that differs only in it is a different job.
func TestBudgetLinesAreDurableAndPartOfTheFingerprint(t *testing.T) {
	db, err := platsqlite.Open(newTestDBPath(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	request := func(id string, budget int) *project.DelegateJob {
		return &project.DelegateJob{ID: id, Role: "implementer", Provider: "claude", Model: "sonnet", Task: "same task", TicketID: "issue-1", BudgetLines: budget}
	}
	other, same := request("job-budget-other", 10), request("job-budget-repeat", 25)
	for _, job := range []*project.DelegateJob{request("job-budget", 25), other, same} {
		if err := repo.Enqueue(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	if other.ID != "job-budget-other" || same.ID != "job-budget" || same.BudgetLines != 25 {
		t.Fatalf("dedup by budget = %q/%d, %q/%d; want a new job then the original", other.ID, other.BudgetLines, same.ID, same.BudgetLines)
	}
}

// TestExecutionTimeoutIsDurableAndPartOfTheFingerprint is S1/S2: the budget
// survives a round trip, a request that differs only in it is a different job,
// and an out-of-range value is rejected by the store.
func TestExecutionTimeoutIsDurableAndPartOfTheFingerprint(t *testing.T) {
	db, err := platsqlite.Open(newTestDBPath(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	ninety := int64(90 * time.Minute / time.Millisecond)
	request := func(id string, ms int64) *project.DelegateJob {
		return &project.DelegateJob{ID: id, Role: "implementer", Provider: "claude", Model: "sonnet", Task: "same task", TicketID: "issue-1", ExecutionTimeoutMS: ms}
	}
	other, same := request("job-timeout-other", int64(time.Minute/time.Millisecond)), request("job-timeout-repeat", ninety)
	for _, job := range []*project.DelegateJob{request("job-timeout", ninety), other, same} {
		if err := repo.Enqueue(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	if other.ID != "job-timeout-other" || same.ID != "job-timeout" || same.ExecutionTimeoutMS != ninety {
		t.Fatalf("dedup by execution timeout = %q/%d, %q/%d; want a new job then the original", other.ID, other.ExecutionTimeoutMS, same.ID, same.ExecutionTimeoutMS)
	}
	stored, err := repo.Get(ctx, "job-timeout")
	if err != nil {
		t.Fatal(err)
	}
	if stored.ExecutionTimeoutMS != ninety {
		t.Fatalf("stored execution timeout = %d, want %d", stored.ExecutionTimeoutMS, ninety)
	}
	if err := repo.Enqueue(ctx, request("job-timeout-invalid", -1)); err == nil {
		t.Fatal("a negative execution timeout was accepted")
	}
}
