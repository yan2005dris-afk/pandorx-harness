package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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
	if _, err := db.Exec("CREATE TABLE a20_writer_probe (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	var journalMode string
	if err := db.QueryRow("PRAGMA journal_mode=DELETE").Scan(&journalMode); err != nil {
		t.Fatal(err)
	}
	if journalMode != "delete" {
		t.Fatalf("journal_mode = %q, want delete for the read-lock probe", journalMode)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PANDORX_DB", dbPath)
	cmd := newJobCmd()
	out := &jobEventsOutputProbe{dbPath: dbPath}
	cmd.SetOut(out)
	cmd.SetArgs([]string{"events", "cli-event", "--workspace", t.TempDir(), "--json", "--limit", "1"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !out.probed {
		t.Fatal("command did not write the response")
	}
	if strings.Contains(out.output.String(), "private prompt") {
		t.Fatalf("command leaked job content: %s", out.output.String())
	}
	var events []project.DelegateJobEvent
	if err := json.Unmarshal(out.output.Bytes(), &events); err != nil {
		t.Fatalf("decode JSON: %v (%s)", err, out.output.String())
	}
	if len(events) != 1 || events[0].CauseCode != project.JobEventCauseCreated {
		t.Fatalf("events = %+v", events)
	}
}

type jobEventsOutputProbe struct {
	dbPath string
	output bytes.Buffer
	probed bool
}

func (w *jobEventsOutputProbe) Write(p []byte) (int, error) {
	if !w.probed {
		w.probed = true
		db, err := platsqlite.OpenReadWrite(w.dbPath)
		if err != nil {
			return 0, err
		}
		defer db.Close()
		if _, err := db.Exec("PRAGMA busy_timeout=100"); err != nil {
			return 0, err
		}
		if _, err := db.Exec("INSERT INTO a20_writer_probe DEFAULT VALUES"); err != nil {
			return 0, fmt.Errorf("query rows remained open while writing response: %w", err)
		}
	}
	return w.output.Write(p)
}
