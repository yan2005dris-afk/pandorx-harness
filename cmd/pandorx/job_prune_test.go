package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestJobPruneCommandDryRunApplyAndRequiredCutoff(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := projectsqlite.NewDelegateJobRepositorySQLite(db.DB).Enqueue(ctx,
		&project.DelegateJob{ID: "cli-prune", Role: "implementer", Provider: "mock", Model: "m", Task: "t"}); err != nil {
		t.Fatal(err)
	}
	old := time.Now().UTC().Add(-48 * time.Hour)
	if _, err := db.ExecContext(ctx, `UPDATE delegation_jobs SET state = 'failed', created_at = ?, finished_at = ? WHERE id = ?`, old, old, "cli-prune"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE delegation_group_events SET created_at = ? WHERE job_id = ?`, old, "cli-prune"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PANDORX_DB", dbPath)
	workspace := t.TempDir()
	cutoff := time.Now().UTC().Add(-24 * time.Hour).Format(time.RFC3339)

	if text := runJobCommand(t, "prune", "--workspace", workspace, "--before", cutoff); !strings.Contains(text, "applied=false jobs=1 attempts=0 events=1") {
		t.Fatalf("dry run text = %q, want the prunable job reported", text)
	}
	if text := runJobCommand(t, "prune", "--workspace", workspace, "--before", cutoff, "--apply"); !strings.Contains(text, "applied=true jobs=1 attempts=0 events=1") {
		t.Fatalf("apply text = %q, want the job pruned", text)
	}
}
