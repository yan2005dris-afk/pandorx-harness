package sqlite_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// seedV20CheckpointWorkspace applies the committed v20 fixture to a temporary
// database and returns its path. The fixture is the historical pre-answer
// shape, so the current binary is the one that migrates it.
func seedV20CheckpointWorkspace(t *testing.T) string {
	t.Helper()
	seed, err := os.ReadFile(filepath.Join("testdata", "workspace_v20_checkpoint.sql"))
	if err != nil {
		t.Fatalf("read v20 fixture: %v", err)
	}
	path := filepath.Join(t.TempDir(), "pandorx.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open fixture database: %v", err)
	}
	if _, err := raw.Exec(string(seed)); err != nil {
		_ = raw.Close()
		t.Fatalf("apply v20 fixture: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close fixture database: %v", err)
	}
	return path
}

func checkpointFileHash(t *testing.T, path string) [32]byte {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return sha256.Sum256(content)
}

// TestV20WorkspaceCheckpointCompatibility opens a real v20 workspace fixture:
// a read-only consumer reads the paused Job without migrating it, the current
// binary migrates in place preserving rows, order and data, and the legacy
// pause is answered once through the shared command path (ADR 0042, A38 WU3).
func TestV20WorkspaceCheckpointCompatibility(t *testing.T) {
	path := seedV20CheckpointWorkspace(t)
	ctx := context.Background()

	// The fixture must really be v20 without the answer columns; a current
	// database would make this test prove nothing about a previous one.
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("reopen fixture: %v", err)
	}
	var version, hasCheckpoint int
	err = raw.QueryRow(`SELECT (SELECT version FROM schema_migrations WHERE scope = 'workspace'),
		(SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'checkpoint_id')`).Scan(&version, &hasCheckpoint)
	_ = raw.Close()
	if err != nil || version != 20 || hasCheckpoint != 0 {
		t.Fatalf("fixture is not a v20 workspace: version=%d checkpoint columns=%d (err %v)", version, hasCheckpoint, err)
	}

	// A read-only consumer (the doctor's mode) reads the pause and leaves the
	// v20 file byte for byte as it was: no migration, column or rewrite.
	before := checkpointFileHash(t, path)
	readOnly, err := platsqlite.OpenReadOnly(path)
	if err != nil {
		t.Fatalf("open v20 fixture read-only: %v", err)
	}
	var state, question string
	if err := readOnly.QueryRow(`SELECT state, question FROM delegation_jobs WHERE id = 'job-paused'`).Scan(&state, &question); err != nil {
		t.Fatalf("read paused row without migrating: %v", err)
	}
	if err := readOnly.Close(); err != nil {
		t.Fatalf("close read-only fixture: %v", err)
	}
	if checkpointFileHash(t, path) != before {
		t.Fatal("read-only open changed the v20 workspace")
	}

	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatalf("open and migrate v20 fixture: %v", err)
	}
	defer db.Close()
	if got, err := db.SchemaVersion(ctx, platsqlite.ScopeWorkspace); err != nil || got != platsqlite.WorkspaceSchemaVersion() {
		t.Fatalf("migrated version = %d (err %v), want %d", got, err, platsqlite.WorkspaceSchemaVersion())
	}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)

	paused, err := repo.Get(ctx, "job-paused")
	if err != nil {
		t.Fatalf("get migrated paused job: %v", err)
	}
	if paused.State != string(project.DelegateJobNeedsInput) || paused.Question != "Which queue?" || paused.StepID != "step-2" ||
		paused.LineageID != "lin-2" || paused.CheckpointID != "" || paused.AnswerCommandID != "" || paused.UserAnswer != "" {
		t.Fatalf("migrated paused job changed: %+v", paused)
	}
	var order string
	if err := db.QueryRow(`SELECT group_concat(id, ',') FROM (SELECT id FROM delegation_jobs ORDER BY seq)`).Scan(&order); err != nil || order != "job-answered,job-paused,job-done" {
		t.Fatalf("job order = %q (err %v), want the v20 sequence", order, err)
	}

	// The legacy pause has no recorded identity; the first answer derives it
	// and records the command without copying the answer into the journal.
	if err := delegate_jobs.AnswerCheckpoint(ctx, repo, delegate_jobs.AnswerInput{
		JobID: "job-paused", Selections: []string{"Kafka"}, Surface: project.AnswerSurfaceCLI,
	}, "tester"); err != nil {
		t.Fatalf("answer migrated legacy pause: %v", err)
	}
	identity, err := project.InputCheckpointIdentityOf(*paused)
	if err != nil {
		t.Fatalf("derive legacy identity: %v", err)
	}
	after, err := repo.Get(ctx, "job-paused")
	if err != nil || after.State != string(project.DelegateJobQueued) || after.CheckpointID != identity.CheckpointID() ||
		after.AnswerCommandID == "" || after.AnsweredBy != "tester" || after.AnsweredAt.IsZero() {
		t.Fatalf("legacy answer = %+v (err %v), want queued with identity, command and attribution", after, err)
	}
	events, err := repo.ListJobEvents(ctx, "job-paused", 0, 100)
	if err != nil {
		t.Fatalf("list answer events: %v", err)
	}
	last := events[len(events)-1]
	if last.Actor != project.JobEventActorHuman || last.CauseCode != project.JobEventCauseHumanAnswer ||
		last.Detail == "" || strings.Contains(last.Detail, "Kafka") {
		t.Fatalf("answer event = %+v, want human/human_answer with a digest only", last)
	}

	// A retry of the same command is a replay: no second run, no second event.
	beforeRetry := len(events)
	err = delegate_jobs.AnswerCheckpoint(ctx, repo, delegate_jobs.AnswerInput{
		JobID: "job-paused", Selections: []string{"Kafka"}, Surface: project.AnswerSurfaceStdio,
	}, "tester")
	if !errors.Is(err, delegate_jobs.ErrAlreadyAnswered) {
		t.Fatalf("retry = %v, want ErrAlreadyAnswered", err)
	}
	retried, err := repo.Get(ctx, "job-paused")
	if err != nil || retried.State != string(project.DelegateJobQueued) || retried.AnswerCommandID != after.AnswerCommandID {
		t.Fatalf("retried job = %+v (err %v), want the first outcome", retried, err)
	}
	if events, err = repo.ListJobEvents(ctx, "job-paused", 0, 100); err != nil || len(events) != beforeRetry {
		t.Fatalf("retry appended an event: %d events (err %v), want %d", len(events), err, beforeRetry)
	}
}
