package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestJobEventsCommandPaginatesJSONWithoutJobContent(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	if err := repo.Enqueue(context.Background(), &project.DelegateJob{ID: "cli-event", Role: "implementer", Task: "private prompt", State: "queued"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PANDORX_DB", dbPath)
	cmd := newJobCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"events", "cli-event", "--workspace", t.TempDir(), "--json", "--limit", "1"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "private prompt") {
		t.Fatalf("command leaked job content: %s", out.String())
	}
	var events []project.DelegateJobEvent
	if err := json.Unmarshal(out.Bytes(), &events); err != nil {
		t.Fatalf("decode JSON: %v (%s)", err, out.String())
	}
	if len(events) != 1 || events[0].CauseCode != project.JobEventCauseCreated {
		t.Fatalf("events = %+v", events)
	}
}
