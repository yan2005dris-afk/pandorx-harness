package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

func TestJobEventsCommandPaginatesJSONWithoutJobContent(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	repo := jobs.NewDelegateJobRepositorySQLite(db.DB)
	if err := repo.Enqueue(context.Background(), &jobs.DelegateJob{ID: "cli-event", Role: "implementer", Task: "private prompt", State: "queued"}); err != nil {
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
	var events []jobs.DelegateJobEvent
	if err := json.Unmarshal(out.output.Bytes(), &events); err != nil {
		t.Fatalf("decode JSON: %v (%s)", err, out.output.String())
	}
	if len(events) != 1 || events[0].CauseCode != jobs.JobEventCauseCreated {
		t.Fatalf("events = %+v", events)
	}
	if events[0].Cursor <= 0 || events[0].Kind != jobs.GroupEventJobState || events[0].State != string(jobs.DelegateJobQueued) {
		t.Fatalf("event does not describe a durable lifecycle transition: %+v", events[0])
	}
	var payload []map[string]json.RawMessage
	if err := json.Unmarshal(out.output.Bytes(), &payload); err != nil {
		t.Fatalf("decode event payload: %v", err)
	}
	for _, field := range []string{"activity", "activity_at", "recent_output", "output", "error", "log", "phase", "heartbeat_alive"} {
		if _, ok := payload[0][field]; ok {
			t.Errorf("durable event unexpectedly includes live activity or content field %q", field)
		}
	}
}

func TestListDurableJobEventsResumesExclusivelyAndClosesReadOnlyDatabase(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	repo := jobs.NewDelegateJobRepositorySQLite(db.DB)
	job := &jobs.DelegateJob{ID: "checkpoint-events", Role: "implementer", Task: "private prompt", State: "queued"}
	if err := repo.Enqueue(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Claim(context.Background(), "event-worker", time.Minute); err != nil {
		t.Fatal(err)
	}
	var journalMode string
	if err := db.QueryRow("PRAGMA journal_mode=DELETE").Scan(&journalMode); err != nil || journalMode != "delete" {
		t.Fatalf("journal_mode = %q, error = %v", journalMode, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PANDORX_DB", dbPath)
	events, err := listDurableJobEvents(context.Background(), t.TempDir(), job.ID, 0, 10)
	if err != nil || len(events) != 2 || events[0].CauseCode != jobs.JobEventCauseCreated || events[1].CauseCode != jobs.JobEventCauseClaimed {
		t.Fatalf("initial events = %+v, error = %v", events, err)
	}
	resumed, err := listDurableJobEvents(context.Background(), t.TempDir(), job.ID, events[0].Cursor, 1)
	if err != nil || len(resumed) != 1 || resumed[0].Cursor <= events[0].Cursor || resumed[0].CauseCode != jobs.JobEventCauseClaimed {
		t.Fatalf("resumed events = %+v, error = %v", resumed, err)
	}
	writer, err := sqlite.OpenReadWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if _, err := writer.Exec("CREATE TABLE a21_writer_probe (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatalf("read-only query left a blocking database handle open: %v", err)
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
		db, err := sqlite.OpenReadWrite(w.dbPath)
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
