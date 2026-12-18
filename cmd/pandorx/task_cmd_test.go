package main

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestTaskCommandCreateSubtaskAndShow(t *testing.T) {
	t.Setenv("PANDORX_HOME", t.TempDir())
	ws := t.TempDir()

	run := func(args ...string) string {
		t.Helper()
		cmd := taskCommand()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("task %v: %v", args, err)
		}
		return out.String()
	}

	out := run("create", "--workspace", ws, "--slug", "board-demo", "--title", "Board Demo", "--status", "progress")
	if !strings.Contains(out, "board-demo [progress]") {
		t.Fatalf("unexpected create output: %s", out)
	}

	run("subtask", "--workspace", ws, "--slug", "board-demo", "--seq", "1", "--title", "Add schema", "--status", "done")

	showOut := run("show", "board-demo", "--workspace", ws)
	if !strings.Contains(showOut, "1. [done] Add schema (implementer)") {
		t.Fatalf("unexpected show output: %s", showOut)
	}

	exportOut := run("export-pdd", "--workspace", ws, "--slug", "board-demo", "--json")
	if !strings.Contains(exportOut, "pdd/progress/board-demo.md") {
		t.Fatalf("unexpected export-pdd output: %s", exportOut)
	}
}

// seedForeignV12Board copies the A34 v12 seed into a temporary database
// without going through the platform opener, so it stays at schema v12.
func seedForeignV12Board(t *testing.T) string {
	t.Helper()
	seed, err := os.ReadFile(filepath.Join("..", "..", "docs", "architecture", "fixtures", "task-persistence", "v1", "workspace_v12_seed.sql"))
	if err != nil {
		t.Fatalf("read v12 seed: %v", err)
	}
	dbPath := filepath.Join(t.TempDir(), "foreign-v12.db")
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open seed database: %v", err)
	}
	if _, err := raw.Exec(string(seed)); err != nil {
		t.Fatalf("apply v12 seed: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close seed database: %v", err)
	}
	return dbPath
}

func TestTaskShowDBDoesNotMigrateForeignDatabase(t *testing.T) {
	dbPath := seedForeignV12Board(t)
	before, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read database before: %v", err)
	}

	cmd := taskCommand()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"show", "dual-store-item", "--db", dbPath})
	runErr := cmd.Execute()
	if runErr == nil {
		t.Fatalf("task show --db on a v12 database succeeded, want a clear version error: %s", out.String())
	}
	if !strings.Contains(runErr.Error(), "workspace schema version 12") || !strings.Contains(runErr.Error(), fmt.Sprintf("want %d", platsqlite.WorkspaceSchemaVersion())) {
		t.Fatalf("error = %v, want it to name the found and expected schema versions", runErr)
	}

	after, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read database after: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("task show --db mutated the foreign database")
	}
}

func TestTaskCreateReportsRevisionConflictAsJSON(t *testing.T) {
	t.Setenv("PANDORX_HOME", t.TempDir())
	ws := t.TempDir()
	run := func(args ...string) (string, error) {
		cmd := taskCommand()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		err := cmd.Execute()
		return out.String(), err
	}
	if _, err := run("create", "--workspace", ws, "--slug", "cas-cli"); err != nil {
		t.Fatalf("create: %v", err)
	}
	out, err := run("create", "--workspace", ws, "--slug", "cas-cli", "--expected-revision", "7", "--json")
	var exit ExitConflict
	if !errors.As(err, &exit) || !strings.Contains(out, `"code": "revision_conflict"`) ||
		!strings.Contains(out, `"actual_revision": 1`) {
		t.Fatalf("conflict = %q, %v; want revision_conflict JSON with expected 7 and actual 1", out, err)
	}
}
