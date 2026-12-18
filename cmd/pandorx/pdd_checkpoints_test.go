package main

import (
	"context"
	"crypto/sha256"
	"os"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/pdd_doctor"
	platformsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// newCheckpointDoctorWorkspace creates a workspace database at the current
// schema for the R9 tests.
func newCheckpointDoctorWorkspace(t *testing.T) (string, *platformsqlite.DB) {
	t.Helper()
	t.Setenv("PANDORX_HOME", t.TempDir())
	root := t.TempDir()
	path, err := storage.ProjectDBPath(root)
	if err != nil {
		t.Fatal(err)
	}
	db, err := platformsqlite.Open(path, platformsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return root, db
}

func checkpointHash(t *testing.T, path string) [32]byte {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return sha256.Sum256(content)
}

// TestCheckpointFindings seeds every R9 finding, proves the report writes
// nothing, and proves a workspace without those rows reports nothing.
func TestCheckpointFindings(t *testing.T) {
	root, db := newCheckpointDoctorWorkspace(t)
	for _, stmt := range []string{
		// A pause without identity that kept an answer.
		`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, state, question, question_details, user_answer, step_id, created_at)
		 VALUES ('job-missing', 1, 'implementer', 'mock', 'test', 't', 'needs_input', 'Which storage?', '{"question":"Which storage?","options":[{"label":"SQLite"}]}', '["SQLite"]', 'step-1', CURRENT_TIMESTAMP)`,
		// A pause whose recorded checkpoint is not the derived one.
		`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, state, question, question_details, checkpoint_id, step_id, created_at)
		 VALUES ('job-mismatch', 2, 'implementer', 'mock', 'test', 't', 'needs_input', 'Which queue?', '{"question":"Which queue?","options":[{"label":"SQS"}]}', 'not-the-derived-id', 'step-2', CURRENT_TIMESTAMP)`,
		// A pause with no question at all.
		`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, state, step_id, created_at)
		 VALUES ('job-noquestion', 3, 'implementer', 'mock', 'test', 't', 'needs_input', 'step-3', CURRENT_TIMESTAMP)`,
		// A command without attribution, and attribution without a command.
		`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, state, question, user_answer, answer_command_id, step_id, created_at)
		 VALUES ('job-half', 4, 'implementer', 'mock', 'test', 't', 'queued', 'Q?', 'yes', 'cmd-half', 'step-4', CURRENT_TIMESTAMP)`,
		`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, state, question, user_answer, answered_by, step_id, created_at)
		 VALUES ('job-attrib', 5, 'implementer', 'mock', 'test', 't', 'queued', 'Q?', 'yes', 'someone', 'step-5', CURRENT_TIMESTAMP)`,
		// A row whose journal disagrees with its recorded command.
		`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, state, question, user_answer, checkpoint_id, answer_command_id, answered_by, answered_at, step_id, created_at)
		 VALUES ('job-event', 6, 'implementer', 'mock', 'test', 't', 'queued', 'Q?', 'yes', 'cp-row', 'cmd-row', 'tester', CURRENT_TIMESTAMP, 'step-6', CURRENT_TIMESTAMP)`,
		`INSERT INTO delegation_group_events (kind, job_id, actor, cause_code, detail, created_at)
		 VALUES ('job_state', 'job-event', 'child_checkpoint', 'human_answer', '{"checkpoint_id":"cp-event","command_id":"cmd-event"}', CURRENT_TIMESTAMP)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed %q: %v", stmt, err)
		}
	}

	path, err := storage.ProjectDBPath(root)
	if err != nil {
		t.Fatal(err)
	}
	before := checkpointHash(t, path)
	findings, err := checkpointFindings(context.Background(), root)
	if err != nil {
		t.Fatalf("checkpoint findings: %v", err)
	}
	report := ""
	for _, finding := range findings {
		if finding.Rule != pdd_doctor.R9 || !strings.HasPrefix(finding.Path, "sqlite:delegation_jobs/") {
			t.Errorf("unexpected finding %+v", finding)
		}
		report += finding.Path + " " + finding.Detail + "\n"
	}
	for _, want := range []string{
		"job-missing", "no checkpoint_id", "still carries an answer",
		"job-mismatch", "derive", "job-noquestion", "has no question",
		"job-half", "lacks its attribution", "job-attrib", "without an answer command",
		"job-event", `actor "child_checkpoint"`, "records command cmd-event",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("R9 report does not contain %q:\n%s", want, report)
		}
	}
	if checkpointHash(t, path) != before {
		t.Fatal("R9 modified the workspace database; the report must be read-only")
	}

	if _, err := db.Exec(`DELETE FROM delegation_group_events; DELETE FROM delegation_jobs;`); err != nil {
		t.Fatal(err)
	}
	if findings, err := checkpointFindings(context.Background(), root); err != nil || len(findings) != 0 {
		t.Fatalf("findings after cleanup = %+v (err %v), want none", findings, err)
	}
}

// TestCheckpointFindingsReadsV20 opens a workspace without the answer columns:
// the report runs on the legacy shape and never migrates it (S7).
func TestCheckpointFindingsReadsV20(t *testing.T) {
	root, db := newCheckpointDoctorWorkspace(t)
	if _, err := db.Exec(`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, state, question, step_id, created_at)
		VALUES ('legacy-pause', 1, 'implementer', 'mock', 'test', 't', 'needs_input', 'Legacy question?', 'step-1', CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`ALTER TABLE delegation_jobs DROP COLUMN checkpoint_id`,
		`ALTER TABLE delegation_jobs DROP COLUMN answer_command_id`,
		`ALTER TABLE delegation_jobs DROP COLUMN answered_by`,
		`ALTER TABLE delegation_jobs DROP COLUMN answered_at`,
		`UPDATE schema_migrations SET version = 20 WHERE scope = 'workspace'`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("shape a v20 workspace: %s: %v", stmt, err)
		}
	}
	path, err := storage.ProjectDBPath(root)
	if err != nil {
		t.Fatal(err)
	}
	before := checkpointHash(t, path)
	if findings, err := checkpointFindings(context.Background(), root); err != nil || len(findings) != 0 {
		t.Fatalf("v20 findings = %+v (err %v), want none", findings, err)
	}
	readOnly, err := platformsqlite.OpenReadOnly(path)
	if err != nil {
		t.Fatalf("reopen v20 workspace: %v", err)
	}
	version, err := readOnly.SchemaVersion(context.Background(), platformsqlite.ScopeWorkspace)
	_ = readOnly.Close()
	if err != nil || version != 20 {
		t.Fatalf("v20 workspace version = %d (err %v), want 20 untouched", version, err)
	}
	if checkpointHash(t, path) != before {
		t.Fatal("R9 migrated or rewrote the v20 workspace; the report must be read-only")
	}
}
