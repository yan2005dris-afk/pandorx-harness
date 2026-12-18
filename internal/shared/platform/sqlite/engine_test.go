package sqlite_test

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestWorkspaceV6MigratesAttemptTableWithoutBackfill(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "workspace-v6.sqlite")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open fresh workspace: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, created_at)
		VALUES ('legacy-job', 1, 'implementer', 'mock', 'm', 'task', CURRENT_TIMESTAMP)`); err != nil {
		t.Fatalf("seed v6 job: %v", err)
	}
	if _, err := db.Exec(`DROP TABLE IF EXISTS delegation_attempts`); err != nil {
		t.Fatalf("remove v7 table: %v", err)
	}
	if _, err := db.Exec(`UPDATE schema_migrations SET version = 6 WHERE scope = 'workspace'`); err != nil {
		t.Fatalf("mark workspace v6: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v6 workspace: %v", err)
	}

	migrated, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("migrate workspace v6 to v11: %v", err)
	}
	defer migrated.Close()

	var version int
	if err := migrated.QueryRow(`SELECT version FROM schema_migrations WHERE scope = 'workspace'`).Scan(&version); err != nil {
		t.Fatalf("read workspace schema version: %v", err)
	}
	if version != sqlite.WorkspaceSchemaVersion() {
		t.Fatalf("workspace schema version = %d, want %d", version, sqlite.WorkspaceSchemaVersion())
	}
	var tableCount int
	if err := migrated.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'delegation_attempts'`).Scan(&tableCount); err != nil {
		t.Fatalf("check attempt table: %v", err)
	}
	if tableCount != 1 {
		t.Fatalf("delegation_attempts table count = %d, want 1", tableCount)
	}
	var jobID string
	if err := migrated.QueryRow(`SELECT id FROM delegation_jobs WHERE id = 'legacy-job'`).Scan(&jobID); err != nil {
		t.Fatalf("read preserved job: %v", err)
	}
	var attemptCount int
	if err := migrated.QueryRow(`SELECT COUNT(*) FROM delegation_attempts WHERE job_id = 'legacy-job'`).Scan(&attemptCount); err != nil {
		t.Fatalf("count legacy attempts: %v", err)
	}
	if attemptCount != 0 {
		t.Fatalf("legacy attempts = %d, want none without claim evidence", attemptCount)
	}
}

// TestWorkspaceV9MigratesJobPriorityWithoutBackfill is S8: the workspace
// upgrade to v10 adds the priority column and claim index without inventing a
// priority for existing jobs.
func TestWorkspaceV9MigratesJobPriorityWithoutBackfill(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "workspace-v9.sqlite")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open fresh workspace: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, created_at, priority)
		VALUES ('prioritized-job', 1, 'implementer', 'mock', 'm', 'task', CURRENT_TIMESTAMP, 7)`); err != nil {
		t.Fatalf("seed prioritized job: %v", err)
	}
	for _, stmt := range []string{
		`DROP INDEX idx_delegation_jobs_state_priority_seq`,
		`ALTER TABLE delegation_jobs DROP COLUMN priority`,
		`UPDATE schema_migrations SET version = 9 WHERE scope = 'workspace'`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v9 workspace: %v", err)
	}

	migrated, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("migrate workspace v9 to v11: %v", err)
	}
	defer migrated.Close()
	var version int
	if err := migrated.QueryRow(`SELECT version FROM schema_migrations WHERE scope = 'workspace'`).Scan(&version); err != nil {
		t.Fatalf("read workspace schema version: %v", err)
	}
	if version != sqlite.WorkspaceSchemaVersion() {
		t.Fatalf("workspace schema version = %d, want %d", version, sqlite.WorkspaceSchemaVersion())
	}
	var priority int
	if err := migrated.QueryRow(`SELECT priority FROM delegation_jobs WHERE id = 'prioritized-job'`).Scan(&priority); err != nil {
		t.Fatalf("read migrated priority: %v", err)
	}
	if priority != 0 {
		t.Fatalf("migrated priority = %d, want the default 0 without backfill", priority)
	}
	for index, want := range map[string]int{"idx_delegation_jobs_state_priority_seq": 1, "idx_delegation_jobs_state_seq": 0} {
		var count int
		if err := migrated.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?`, index).Scan(&count); err != nil {
			t.Fatalf("check index %s: %v", index, err)
		}
		if count != want {
			t.Fatalf("index %s count = %d, want %d", index, count, want)
		}
	}
}

// TestWorkspaceV10MigratesSchedulerCapacityIndex is S7/S8: the v11 workspace
// adds the index the scheduler uses to count active jobs per provider/model,
// keeps existing rows and invents no scheduling data.
func TestWorkspaceV10MigratesSchedulerCapacityIndex(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "workspace-v10.sqlite")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open fresh workspace: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, state, created_at)
		VALUES ('running-job', 1, 'implementer', 'claude', 'opus', 'task', 'running', CURRENT_TIMESTAMP)`); err != nil {
		t.Fatalf("seed running job: %v", err)
	}
	if _, err := db.Exec(`DROP INDEX idx_delegation_jobs_state_provider_model`); err != nil {
		t.Fatalf("drop capacity index: %v", err)
	}
	if _, err := db.Exec(`UPDATE schema_migrations SET version = 10 WHERE scope = 'workspace'`); err != nil {
		t.Fatalf("mark workspace v10: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v10 workspace: %v", err)
	}

	migrated, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("migrate workspace v10 to v11: %v", err)
	}
	defer migrated.Close()
	var version, indexes int
	if err := migrated.QueryRow(`SELECT version FROM schema_migrations WHERE scope = 'workspace'`).Scan(&version); err != nil {
		t.Fatalf("read workspace schema version: %v", err)
	}
	if version != sqlite.WorkspaceSchemaVersion() {
		t.Fatalf("workspace schema version = %d, want %d", version, sqlite.WorkspaceSchemaVersion())
	}
	var provider, model string
	if err := migrated.QueryRow(`SELECT provider, model FROM delegation_jobs WHERE id = 'running-job'`).Scan(&provider, &model); err != nil {
		t.Fatalf("read preserved job: %v", err)
	}
	if provider != "claude" || model != "opus" {
		t.Fatalf("preserved job = %s/%s, want claude/opus", provider, model)
	}
	if err := migrated.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_delegation_jobs_state_provider_model'`).Scan(&indexes); err != nil {
		t.Fatalf("read capacity index: %v", err)
	}
	if indexes != 1 {
		t.Fatalf("capacity index count = %d, want 1", indexes)
	}
}

// TestWorkspaceV16MigratesExecutionTimeoutWithoutBackfill is S1: the v17
// workspace adds the per-job execution timeout column with its 0 default and
// invents no timeout for jobs queued before the upgrade.
func TestWorkspaceV16MigratesExecutionTimeoutWithoutBackfill(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "workspace-v16.sqlite")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open fresh workspace: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, created_at, execution_timeout_ms)
		VALUES ('legacy-job', 1, 'implementer', 'mock', 'm', 'task', CURRENT_TIMESTAMP, 900000)`); err != nil {
		t.Fatalf("seed v16 job: %v", err)
	}
	for _, stmt := range []string{
		`ALTER TABLE delegation_jobs DROP COLUMN execution_timeout_ms`,
		`UPDATE schema_migrations SET version = 16 WHERE scope = 'workspace'`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v16 workspace: %v", err)
	}

	migrated, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("migrate workspace v16 to v17: %v", err)
	}
	defer migrated.Close()
	var version int
	if err := migrated.QueryRow(`SELECT version FROM schema_migrations WHERE scope = 'workspace'`).Scan(&version); err != nil {
		t.Fatalf("read workspace schema version: %v", err)
	}
	if version != sqlite.WorkspaceSchemaVersion() {
		t.Fatalf("workspace schema version = %d, want %d", version, sqlite.WorkspaceSchemaVersion())
	}
	var typ, dflt string
	var notNull int
	if err := migrated.QueryRow(`SELECT type, "notnull", COALESCE(dflt_value, '') FROM pragma_table_info('delegation_jobs') WHERE name = 'execution_timeout_ms'`).Scan(&typ, &notNull, &dflt); err != nil {
		t.Fatalf("read execution_timeout_ms shape: %v", err)
	}
	if typ != "INTEGER" || notNull != 1 || dflt != "0" {
		t.Fatalf("execution_timeout_ms = %s notnull=%d default=%q, want INTEGER NOT NULL DEFAULT 0", typ, notNull, dflt)
	}
	var timeout int64
	if err := migrated.QueryRow(`SELECT execution_timeout_ms FROM delegation_jobs WHERE id = 'legacy-job'`).Scan(&timeout); err != nil {
		t.Fatalf("read preserved job: %v", err)
	}
	if timeout != 0 {
		t.Fatalf("migrated execution timeout = %d, want the disabled default without backfill", timeout)
	}
}

func TestWorkspaceV7MigratesAttemptMetadataWithoutInferringHistory(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "workspace-v7.sqlite")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open fresh workspace: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO delegation_jobs (id, seq, role, provider, model, task, created_at)
		VALUES ('legacy-job', 1, 'implementer', 'mock', 'm', 'task', CURRENT_TIMESTAMP)`); err != nil {
		t.Fatalf("seed v7 job: %v", err)
	}
	if _, err := db.Exec(`DROP TABLE delegation_attempts`); err != nil {
		t.Fatalf("replace v8 attempts table with v7 shape: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE delegation_attempts (
		id TEXT PRIMARY KEY, job_id TEXT NOT NULL, lease_generation INTEGER NOT NULL,
		claimed_by TEXT NOT NULL, claimed_at TIMESTAMP NOT NULL,
		UNIQUE (job_id, lease_generation), FOREIGN KEY (job_id) REFERENCES delegation_jobs(id) ON DELETE CASCADE
	)`); err != nil {
		t.Fatalf("create v7 attempts table: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO delegation_attempts (id, job_id, lease_generation, claimed_by, claimed_at)
		VALUES ('attempt-v7', 'legacy-job', 3, 'worker-v7', '2026-12-15T12:00:00Z')`); err != nil {
		t.Fatalf("seed v7 attempt: %v", err)
	}
	if _, err := db.Exec(`UPDATE schema_migrations SET version = 7 WHERE scope = 'workspace'`); err != nil {
		t.Fatalf("mark workspace v7: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v7 workspace: %v", err)
	}

	migrated, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("migrate workspace v7 to v11: %v", err)
	}
	defer migrated.Close()
	var version int
	if err := migrated.QueryRow(`SELECT version FROM schema_migrations WHERE scope = 'workspace'`).Scan(&version); err != nil {
		t.Fatalf("read workspace schema version: %v", err)
	}
	if version != sqlite.WorkspaceSchemaVersion() {
		t.Fatalf("workspace schema version = %d, want %d", version, sqlite.WorkspaceSchemaVersion())
	}
	var id, jobID, claimedBy, state string
	var number, generation int64
	var provider, model, resultCode, errorCode, lineageID, stepID sql.NullString
	var startedAt, finishedAt sql.NullTime
	if err := migrated.QueryRow(`SELECT id, job_id, attempt_number, lease_generation, claimed_by, state,
		provider, model, started_at, finished_at, result_code, error_code, lineage_id, step_id
		FROM delegation_attempts WHERE id = 'attempt-v7'`).Scan(
		&id, &jobID, &number, &generation, &claimedBy, &state, &provider, &model, &startedAt, &finishedAt,
		&resultCode, &errorCode, &lineageID, &stepID); err != nil {
		t.Fatalf("read migrated attempt: %v", err)
	}
	if id != "attempt-v7" || jobID != "legacy-job" || claimedBy != "worker-v7" || generation != 3 || number != 3 {
		t.Fatalf("migrated attempt identity = %q/%q/%d/%d/%q", id, jobID, number, generation, claimedBy)
	}
	if state != "legacy_unknown" || provider.Valid || model.Valid || startedAt.Valid || finishedAt.Valid ||
		resultCode.Valid || errorCode.Valid || lineageID.Valid || stepID.Valid {
		t.Fatalf("migration inferred unknown attempt metadata: state=%q provider=%v model=%v started=%v finished=%v result=%v error=%v lineage=%v step=%v",
			state, provider, model, startedAt, finishedAt, resultCode, errorCode, lineageID, stepID)
	}
	var indexCount int
	if err := migrated.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_delegation_attempts_job_number'`).Scan(&indexCount); err != nil {
		t.Fatalf("read attempt-number index: %v", err)
	}
	if indexCount != 1 {
		t.Fatalf("attempt-number index count = %d, want 1", indexCount)
	}
}

func TestOpenReadOnlyReadsExistingDatabaseWithoutChangingData(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "existing db.sqlite")
	writer, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := writer.Exec(`INSERT INTO project_decisions (id, category, title, payload, updated_at) VALUES ('d1', 'decision', 'title', '{}', CURRENT_TIMESTAMP)`); err != nil {
		t.Fatalf("seed database: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	before, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read database before: %v", err)
	}

	reader, err := sqlite.OpenReadOnly(dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnly: %v", err)
	}
	var count int
	if err := reader.QueryRow("SELECT COUNT(*) FROM project_decisions").Scan(&count); err != nil {
		t.Fatalf("read existing row: %v", err)
	}
	if count != 1 {
		t.Fatalf("row count = %d, want 1", count)
	}
	if _, err := reader.Exec(`INSERT INTO project_decisions (id, category, title, payload, updated_at) VALUES ('d2', 'decision', 'other', '{}', CURRENT_TIMESTAMP)`); err == nil {
		t.Fatal("OpenReadOnly allowed a write")
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("close reader: %v", err)
	}
	after, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read database after: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("read-only access changed the database file")
	}
}

func TestOpenReadOnlyWindowsDrivePath(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires a Windows drive-letter path")
	}
	dbPath := filepath.Join(t.TempDir(), "windows path.sqlite")
	writer, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := writer.Exec("CREATE TABLE read_only_regression (value TEXT)"); err != nil {
		_ = writer.Close()
		t.Fatalf("create test table: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}

	reader, err := sqlite.OpenReadOnly(dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnly with Windows drive path: %v", err)
	}
	defer reader.Close()
	var queryOnly int
	if err := reader.QueryRow("PRAGMA query_only").Scan(&queryOnly); err != nil {
		t.Fatalf("read query_only: %v", err)
	}
	if queryOnly != 1 {
		t.Fatalf("query_only = %d, want 1", queryOnly)
	}
	if _, err := reader.Exec("INSERT INTO read_only_regression VALUES ('write')"); err == nil {
		t.Fatal("OpenReadOnly allowed a write")
	}
}

func TestOpenReadOnlyDoesNotCreateMissingDatabase(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "missing.sqlite")
	if _, err := sqlite.OpenReadOnly(dbPath); err == nil {
		t.Fatal("OpenReadOnly succeeded for a missing database")
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("missing database was created, stat error = %v", err)
	}
}

func TestOpenInMemoryWorkspace(t *testing.T) {
	db, err := sqlite.OpenWithConfig(sqlite.Config{Path: ":memory:", Scope: sqlite.ScopeWorkspace})
	if err != nil {
		t.Fatalf("Open workspace: %v", err)
	}
	defer db.Close()

	var journalMode string
	if err := db.QueryRow("PRAGMA journal_mode;").Scan(&journalMode); err != nil {
		t.Fatalf("PRAGMA journal_mode: %v", err)
	}
	if journalMode == "" {
		t.Fatal("empty journal_mode")
	}

	var busyTimeout int
	if err := db.QueryRow("PRAGMA busy_timeout;").Scan(&busyTimeout); err != nil {
		t.Fatalf("PRAGMA busy_timeout: %v", err)
	}
	if busyTimeout != 5000 {
		t.Fatalf("expected busy_timeout 5000, got %d", busyTimeout)
	}

	// Workspace should have: lineages, step_records, receipts, capabilities,
	// project_decisions, chat_sessions, chat_messages, delegation_jobs
	// (Knowledge tables should NOT exist)
	tables := []string{
		"lineages",
		"step_records",
		"receipts",
		"capabilities",
		"project_decisions",
		"chat_sessions",
		"chat_messages",
		"delegation_jobs",
		"workspace_symbols",
	}

	for _, tbl := range tables {
		var name string
		err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name=?;", tbl).Scan(&name)
		if err != nil {
			t.Fatalf("table %q not created: %v", tbl, err)
		}
		if name == "" {
			t.Fatalf("table %q expected but not found", tbl)
		}
	}

	// Knowledge tables should NOT exist in workspace
	knowledgeTables := []string{"knowledge_topics", "knowledge_items"}
	for _, tbl := range knowledgeTables {
		var name string
		err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name=?;", tbl).Scan(&name)
		if err == nil && name != "" {
			t.Fatalf("table %q should not exist in workspace scope", tbl)
		}
	}
}

func TestOpenMigratesTicketWorktreeColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.sqlite")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open legacy database: %v", err)
	}
	_, err = legacy.Exec(`CREATE TABLE delegation_jobs (
		id TEXT PRIMARY KEY, seq INTEGER NOT NULL, role TEXT NOT NULL, provider TEXT NOT NULL,
		model TEXT NOT NULL, task TEXT NOT NULL, ticket_id TEXT, skills TEXT, idempotency_key TEXT,
		state TEXT, question TEXT, user_answer TEXT, require_review_approval INTEGER, result_code TEXT,
		question_details TEXT, lineage_id TEXT, step_id TEXT, output TEXT, error TEXT, created_at DATETIME,
		claimed_by TEXT, lease_expires_at DATETIME, finished_at DATETIME
	)`)
	if err != nil {
		_ = legacy.Close()
		t.Fatalf("create legacy delegation_jobs: %v", err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatalf("close legacy database: %v", err)
	}

	db, err := sqlite.Open(path)
	if err != nil {
		t.Fatalf("Open migrated database: %v", err)
	}
	defer db.Close()
	for _, column := range []string{"base_branch", "resume", "cancel_reason"} {
		t.Run(column, func(t *testing.T) {
			var count int
			if err := db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = ?", column).Scan(&count); err != nil {
				t.Fatalf("inspect %s: %v", column, err)
			}
			if count != 1 {
				t.Errorf("column %s exists = %t, want true", column, count == 1)
			}
		})
	}
}

func TestOpenInMemoryKnowledge(t *testing.T) {
	db, err := sqlite.OpenWithConfig(sqlite.Config{Path: ":memory:", Scope: sqlite.ScopeKnowledge})
	if err != nil {
		t.Fatalf("Open knowledge: %v", err)
	}
	defer db.Close()

	var journalMode string
	if err := db.QueryRow("PRAGMA journal_mode;").Scan(&journalMode); err != nil {
		t.Fatalf("PRAGMA journal_mode: %v", err)
	}
	if journalMode == "" {
		t.Fatal("empty journal_mode")
	}

	var busyTimeout int
	if err := db.QueryRow("PRAGMA busy_timeout;").Scan(&busyTimeout); err != nil {
		t.Fatalf("PRAGMA busy_timeout: %v", err)
	}
	if busyTimeout != 5000 {
		t.Fatalf("expected busy_timeout 5000, got %d", busyTimeout)
	}

	// Knowledge should have: knowledge_topics, knowledge_items
	// (Workspace tables should NOT exist)
	tables := []string{
		"knowledge_topics",
		"knowledge_items",
	}

	for _, tbl := range tables {
		var name string
		err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name=?;", tbl).Scan(&name)
		if err != nil {
			t.Fatalf("table %q not created: %v", tbl, err)
		}
		if name == "" {
			t.Fatalf("table %q expected but not found", tbl)
		}
	}

	// Legacy knowledge tables and workspace tables should NOT exist in knowledge scope
	forbiddenTables := []string{
		"knowledge_tech_docs",
		"knowledge_community_gotchas",
		"lineages",
		"step_records",
		"receipts",
		"capabilities",
		"project_decisions",
		"chat_sessions",
		"chat_messages",
		"delegation_jobs",
	}
	for _, tbl := range forbiddenTables {
		var name string
		err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name=?;", tbl).Scan(&name)
		if err == nil && name != "" {
			t.Fatalf("table %q should not exist in knowledge scope", tbl)
		}
	}
}

func TestOpenOnDiskWALModeWorkspace(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")

	db, err := sqlite.OpenWithConfig(sqlite.Config{Path: dbPath, Scope: sqlite.ScopeWorkspace})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	var journalMode string
	if err := db.QueryRow("PRAGMA journal_mode;").Scan(&journalMode); err != nil {
		t.Fatalf("PRAGMA journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Fatalf("expected journal_mode wal, got %q", journalMode)
	}

	// Verify workspace tables exist
	for _, tbl := range []string{"lineages", "step_records", "receipts", "capabilities", "project_decisions", "chat_sessions", "chat_messages", "delegation_jobs"} {
		var name string
		err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name=?;", tbl).Scan(&name)
		if err != nil {
			t.Fatalf("table %q not created: %v", tbl, err)
		}
		if name == "" {
			t.Fatalf("table %q expected but not found", tbl)
		}
	}

	// Knowledge tables should NOT exist
	for _, tbl := range []string{"knowledge_topics", "knowledge_items"} {
		var name string
		err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name=?;", tbl).Scan(&name)
		if err == nil && name != "" {
			t.Fatalf("table %q should not exist in workspace scope on disk", tbl)
		}
	}
}

func TestOpenOnDiskWALModeKnowledge(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")

	db, err := sqlite.OpenWithConfig(sqlite.Config{Path: dbPath, Scope: sqlite.ScopeKnowledge})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	var journalMode string
	if err := db.QueryRow("PRAGMA journal_mode;").Scan(&journalMode); err != nil {
		t.Fatalf("PRAGMA journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Fatalf("expected journal_mode wal, got %q", journalMode)
	}

	// Verify knowledge tables exist
	for _, tbl := range []string{"knowledge_topics", "knowledge_items"} {
		var name string
		err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name=?;", tbl).Scan(&name)
		if err != nil {
			t.Fatalf("table %q not created: %v", tbl, err)
		}
		if name == "" {
			t.Fatalf("table %q expected but not found", tbl)
		}
	}

	// Workspace tables should NOT exist
	for _, tbl := range []string{"lineages", "step_records", "receipts", "capabilities", "project_decisions", "chat_sessions", "chat_messages", "delegation_jobs"} {
		var name string
		err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name=?;", tbl).Scan(&name)
		if err == nil && name != "" {
			t.Fatalf("table %q should not exist in knowledge scope on disk", tbl)
		}
	}
}

func TestKnowledgeItemsSchema(t *testing.T) {
	db, err := sqlite.OpenWithConfig(sqlite.Config{Path: ":memory:", Scope: sqlite.ScopeKnowledge})
	if err != nil {
		t.Fatalf("Open(:memory:): %v", err)
	}
	defer db.Close()

	ctx := context.Background()

	// 1. Insert into knowledge_topics
	_, err = db.ExecContext(ctx, `
		INSERT INTO knowledge_topics (id, name, slug, category, description, created_at)
		VALUES ('topic-go', 'Go', 'go', 'language', 'The Go programming language', CURRENT_TIMESTAMP);
	`)
	if err != nil {
		t.Fatalf("insert topic failed: %v", err)
	}

	// 2. Insert into knowledge_items
	_, err = db.ExecContext(ctx, `
		INSERT INTO knowledge_items (id, topic_id, kind, title, source_url, payload, score, created_at, updated_at)
		VALUES ('item-go-concurrency', 'topic-go', 'gotcha', 'Concurrency gotcha', 'https://example.com', 'Some payload', 5, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
	`)
	if err != nil {
		t.Fatalf("insert item failed: %v", err)
	}

	// 3. Test foreign key cascade delete
	_, err = db.ExecContext(ctx, "DELETE FROM knowledge_topics WHERE id = 'topic-go';")
	if err != nil {
		t.Fatalf("delete topic failed: %v", err)
	}

	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM knowledge_items WHERE topic_id = 'topic-go';").Scan(&count); err != nil {
		t.Fatalf("count items failed: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected items to be cascade-deleted, got count = %d", count)
	}

	// 4. Test index on topic_id
	var idxName string
	err = db.QueryRowContext(ctx, "SELECT name FROM sqlite_master WHERE type='index' AND tbl_name='knowledge_items' AND name LIKE 'idx_knowledge_items_topic_id%';").Scan(&idxName)
	if err != nil {
		t.Fatalf("index lookup failed: %v", err)
	}
	if idxName == "" {
		t.Fatal("expected idx_knowledge_items_topic_id index")
	}
}

func TestKnowledgeItemsIndexes(t *testing.T) {
	db, err := sqlite.OpenWithConfig(sqlite.Config{Path: ":memory:", Scope: sqlite.ScopeKnowledge})
	if err != nil {
		t.Fatalf("Open(:memory:): %v", err)
	}
	defer db.Close()

	ctx := context.Background()

	// Verify all three indexes exist
	for _, idx := range []string{
		"idx_knowledge_items_topic_id",
		"idx_knowledge_items_kind",
		"idx_knowledge_items_source_url",
	} {
		var idxName string
		err := db.QueryRowContext(ctx, "SELECT name FROM sqlite_master WHERE type='index' AND tbl_name='knowledge_items' AND name=?;", idx).Scan(&idxName)
		if err != nil {
			t.Fatalf("index %q lookup failed: %v", idx, err)
		}
		if idxName == "" {
			t.Fatalf("expected idx_knowledge_items_* index, got empty")
		}
	}
}

func TestRelationSchemasStayWithinTheirDatabaseScope(t *testing.T) {
	tests := []struct {
		name      string
		scope     sqlite.DatabaseScope
		want      []string
		forbidden []string
	}{
		{
			name:      "workspace",
			scope:     sqlite.ScopeWorkspace,
			want:      []string{"project_relations", "project_record_index"},
			forbidden: []string{"knowledge_relations"},
		},
		{
			name:      "knowledge",
			scope:     sqlite.ScopeKnowledge,
			want:      []string{"knowledge_relations"},
			forbidden: []string{"project_relations", "project_record_index"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, err := sqlite.OpenWithConfig(sqlite.Config{Path: ":memory:", Scope: tt.scope})
			if err != nil {
				t.Fatalf("open %s database: %v", tt.name, err)
			}
			defer db.Close()

			for _, table := range tt.want {
				var found string
				if err := db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&found); err != nil {
					t.Errorf("expected table %q: %v", table, err)
				}
			}
			for _, table := range tt.forbidden {
				var count int
				if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&count); err != nil {
					t.Fatalf("check forbidden table %q: %v", table, err)
				}
				if count != 0 {
					t.Errorf("table %q leaked into %s scope", table, tt.name)
				}
			}
		})
	}
}

func TestConcurrentTransactionsWorkspace(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "concurrent.db")

	db, err := sqlite.OpenWithConfig(sqlite.Config{Path: dbPath, Scope: sqlite.ScopeWorkspace})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	var wg sync.WaitGroup
	workers := 10

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			err := db.WithTx(ctx, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, "INSERT INTO project_decisions (id, category, title, payload, updated_at) VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)",
					fmt.Sprintf("id-%d", id), "decision", "test", "{}")
				return err
			})
			if err != nil {
				t.Errorf("worker %d failed: %v", id, err)
			}
		}(i)
	}

	wg.Wait()

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM project_decisions;").Scan(&count); err != nil {
		t.Fatalf("count query: %v", err)
	}
	if count != workers {
		t.Fatalf("expected %d rows, got %d", workers, count)
	}
}

func TestConcurrentTransactionsKnowledge(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "concurrent.db")

	db, err := sqlite.OpenWithConfig(sqlite.Config{Path: dbPath, Scope: sqlite.ScopeKnowledge})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	var wg sync.WaitGroup
	workers := 10

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			err := db.WithTx(ctx, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, "INSERT INTO knowledge_topics (id, name, slug, category, description, created_at) VALUES (?, ?, ?, ?, ?, ?)",
					fmt.Sprintf("topic-%d", id), "topic", fmt.Sprintf("topic%d", id), "desc", "test", time.Now().UTC().Format("2006-01-02 15:04:05"))
				return err
			})
			if err != nil {
				t.Errorf("worker %d failed: %v", id, err)
			}
		}(i)
	}

	wg.Wait()

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM knowledge_topics;").Scan(&count); err != nil {
		t.Fatalf("count query: %v", err)
	}
	if count != workers {
		t.Fatalf("expected %d rows, got %d", workers, count)
	}
}

func TestLegacyKnowledgeMigrationAndIdempotency(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy-knowledge.db")

	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	legacyDDL := `
CREATE TABLE knowledge_tech_docs (
	library_id TEXT PRIMARY KEY,
	technology TEXT NOT NULL,
	payload TEXT NOT NULL,
	updated_at TIMESTAMP NOT NULL
);
CREATE TABLE knowledge_community_gotchas (
	query TEXT PRIMARY KEY,
	score INTEGER NOT NULL DEFAULT 0,
	payload TEXT NOT NULL,
	updated_at TIMESTAMP NOT NULL
);`
	if _, err := rawDB.Exec(legacyDDL); err != nil {
		_ = rawDB.Close()
		t.Fatalf("create legacy tables: %v", err)
	}
	docPayload := `{"library_id":"/go.etcd.io/bbolt","technology":"bbolt","content":"bbolt docs","vector":[0.5,0.5]}`
	gotchaPayload := `{"query":"sqlite wal lock","title":"SQLite WAL locking","problem":"database locked","solution":"set busy_timeout","source_url":"https://stackoverflow.com/q/123","community":"StackOverflow","score":42,"vector":[1.0,0.0]}`
	if _, err := rawDB.Exec(`INSERT INTO knowledge_tech_docs (library_id, technology, payload, updated_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP)`,
		"/go.etcd.io/bbolt", "bbolt", docPayload); err != nil {
		_ = rawDB.Close()
		t.Fatalf("insert legacy doc: %v", err)
	}
	if _, err := rawDB.Exec(`INSERT INTO knowledge_community_gotchas (query, score, payload, updated_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP)`,
		"sqlite wal lock", 42, gotchaPayload); err != nil {
		_ = rawDB.Close()
		t.Fatalf("insert legacy gotcha: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	db, err := sqlite.Open(dbPath, sqlite.ScopeKnowledge)
	if err != nil {
		t.Fatalf("sqlite.Open migration: %v", err)
	}

	for _, legacyTable := range []string{"knowledge_tech_docs", "knowledge_community_gotchas"} {
		var cnt int
		if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?;", legacyTable).Scan(&cnt); err != nil {
			t.Fatalf("check legacy table %s: %v", legacyTable, err)
		}
		if cnt != 0 {
			t.Fatalf("legacy table %s still exists after migration", legacyTable)
		}
	}

	var docTitle, docSource, docPayloadGot string
	if err := db.QueryRow("SELECT title, source_url, payload FROM knowledge_items WHERE id = ? AND kind = 'doc';", "doc:/go.etcd.io/bbolt").
		Scan(&docTitle, &docSource, &docPayloadGot); err != nil {
		t.Fatalf("query migrated doc: %v", err)
	}
	if docTitle != "bbolt (/go.etcd.io/bbolt)" || docSource != "https://go.etcd.io/bbolt" || docPayloadGot != docPayload {
		t.Fatalf("migrated doc mismatch: title=%q source=%q payload=%q", docTitle, docSource, docPayloadGot)
	}

	var gotchaTitle, gotchaSource, gotchaPayloadGot string
	var gotchaScore int
	if err := db.QueryRow("SELECT title, source_url, score, payload FROM knowledge_items WHERE id = ? AND kind = 'gotcha';", "gotcha:sqlite wal lock").
		Scan(&gotchaTitle, &gotchaSource, &gotchaScore, &gotchaPayloadGot); err != nil {
		t.Fatalf("query migrated gotcha: %v", err)
	}
	if gotchaTitle != "SQLite WAL locking" || gotchaSource != "https://stackoverflow.com/q/123" || gotchaScore != 42 || gotchaPayloadGot != gotchaPayload {
		t.Fatalf("migrated gotcha mismatch: title=%q source=%q score=%d payload=%q", gotchaTitle, gotchaSource, gotchaScore, gotchaPayloadGot)
	}

	if err := db.Close(); err != nil {
		t.Fatalf("close migrated db: %v", err)
	}

	// Idempotent re-open
	db2, err := sqlite.Open(dbPath, sqlite.ScopeKnowledge)
	if err != nil {
		t.Fatalf("re-open migrated db: %v", err)
	}
	defer db2.Close()
	var itemCount int
	if err := db2.QueryRow("SELECT COUNT(*) FROM knowledge_items;").Scan(&itemCount); err != nil {
		t.Fatalf("count knowledge_items: %v", err)
	}
	if itemCount != 2 {
		t.Fatalf("expected 2 migrated items after re-open, got %d", itemCount)
	}
}

// TestSchemaMigrationMarkerRecordsVersion verifies that opening a database
// records the schema version marker so subsequent opens skip the backfill.
func TestSchemaMigrationMarkerRecordsVersion(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "versioned.db")

	// First open: creates schema and records version
	db, err := sqlite.OpenWithConfig(sqlite.Config{Path: dbPath, Scope: sqlite.ScopeWorkspace})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	// Check schema_migrations table exists and has the workspace marker
	var version int
	err = db.QueryRow("SELECT version FROM schema_migrations WHERE scope = 'workspace'").Scan(&version)
	if err != nil {
		t.Fatalf("read schema_migrations: %v", err)
	}
	if version < 1 {
		t.Fatalf("expected version >= 1, got %d", version)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Second open: should reuse the marker, not re-run backfill
	db2, err := sqlite.OpenWithConfig(sqlite.Config{Path: dbPath, Scope: sqlite.ScopeWorkspace})
	if err != nil {
		t.Fatalf("re-open: %v", err)
	}
	defer db2.Close()

	err = db2.QueryRow("SELECT version FROM schema_migrations WHERE scope = 'workspace'").Scan(&version)
	if err != nil {
		t.Fatalf("read schema_migrations after re-open: %v", err)
	}
	if version < 1 {
		t.Fatalf("expected version >= 1 after re-open, got %d", version)
	}
}

// TestSchemaMigrationMarkerPerScope verifies that workspace and knowledge
// databases track independent schema versions.
func TestSchemaMigrationMarkerPerScope(t *testing.T) {
	dir := t.TempDir()

	// Open workspace
	wsPath := filepath.Join(dir, "ws.db")
	ws, err := sqlite.OpenWithConfig(sqlite.Config{Path: wsPath, Scope: sqlite.ScopeWorkspace})
	if err != nil {
		t.Fatalf("Open workspace: %v", err)
	}
	var wsVersion int
	err = ws.QueryRow("SELECT version FROM schema_migrations WHERE scope = 'workspace'").Scan(&wsVersion)
	if err != nil {
		t.Fatalf("read workspace version: %v", err)
	}
	if wsVersion < 1 {
		t.Fatalf("workspace version < 1: %d", wsVersion)
	}
	if err := ws.Close(); err != nil {
		t.Fatalf("close workspace: %v", err)
	}

	// Open knowledge
	knPath := filepath.Join(dir, "kn.db")
	kn, err := sqlite.OpenWithConfig(sqlite.Config{Path: knPath, Scope: sqlite.ScopeKnowledge})
	if err != nil {
		t.Fatalf("Open knowledge: %v", err)
	}
	var knVersion int
	err = kn.QueryRow("SELECT version FROM schema_migrations WHERE scope = 'knowledge'").Scan(&knVersion)
	if err != nil {
		t.Fatalf("read knowledge version: %v", err)
	}
	if knVersion < 1 {
		t.Fatalf("knowledge version < 1: %d", knVersion)
	}
	if err := kn.Close(); err != nil {
		t.Fatalf("close knowledge: %v", err)
	}
}

// TestBackfillSkippedOnReopen verifies that FTS backfill queries are NOT
// executed on a re-open when the marker already exists.
func TestBackfillSkippedOnReopen(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "backfill-skip.db")

	// First open: creates schema + runs backfill
	db, err := sqlite.OpenWithConfig(sqlite.Config{Path: dbPath, Scope: sqlite.ScopeWorkspace})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	// Insert a decision so the FTS table has content
	ctx := context.Background()
	_, err = db.ExecContext(ctx, `
INSERT INTO project_decisions (id, category, title, payload, updated_at)
VALUES ('d1', 'test', 'First decision', '{"content":"hello world"}', CURRENT_TIMESTAMP)`)
	if err != nil {
		t.Fatalf("insert decision: %v", err)
	}

	// Verify FTS trigger populated the row
	var ftsCount int
	err = db.QueryRow("SELECT COUNT(*) FROM project_decisions_fts").Scan(&ftsCount)
	if err != nil {
		t.Fatalf("count fts: %v", err)
	}
	if ftsCount != 1 {
		t.Fatalf("expected 1 fts row, got %d", ftsCount)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Re-open: should NOT re-run backfill (marker exists)
	db2, err := sqlite.OpenWithConfig(sqlite.Config{Path: dbPath, Scope: sqlite.ScopeWorkspace})
	if err != nil {
		t.Fatalf("re-open: %v", err)
	}
	defer db2.Close()

	// FTS should still have exactly 1 row (no duplicate from backfill)
	err = db2.QueryRow("SELECT COUNT(*) FROM project_decisions_fts").Scan(&ftsCount)
	if err != nil {
		t.Fatalf("count fts after re-open: %v", err)
	}
	if ftsCount != 1 {
		t.Fatalf("expected 1 fts row after re-open, got %d (backfill may have duplicated)", ftsCount)
	}
}

// TestBackfillAtomicWithMarker verifies that if the project decision backfill fails, the
// version marker is NOT committed.
func TestBackfillAtomicRollbackOnFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollback.db")
	db, err := sqlite.Open(path, sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
INSERT INTO project_decisions(id, category, title, payload, updated_at)
VALUES ('d1', 'decision', 'Decision', '{"content":"restored decision"}', CURRENT_TIMESTAMP);
UPDATE schema_migrations SET version = 2 WHERE scope = 'workspace';
DROP TABLE project_decisions_fts;
CREATE TABLE project_decisions_fts (id TEXT, title TEXT, content TEXT CHECK(content = 'previous contents'));
INSERT INTO project_decisions_fts(id, title, content) VALUES ('d1', 'Decision', 'previous contents');
`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	failed, err := sqlite.Open(path, sqlite.ScopeWorkspace)
	if err == nil {
		failed.Close()
		t.Fatal("expected backfill to fail on invalid project decisions FTS")
	}
	if !strings.Contains(err.Error(), "backfill project_decisions_fts") {
		t.Fatalf("expected failure during project decision backfill, got %v", err)
	}

	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var content string
	if err := raw.QueryRow("SELECT content FROM project_decisions_fts WHERE id = 'd1'").Scan(&content); err != nil || content != "previous contents" {
		t.Fatalf("index after rollback = %q, err = %v", content, err)
	}
	var version int
	if err := raw.QueryRow("SELECT version FROM schema_migrations WHERE scope = 'workspace'").Scan(&version); err != nil || version != 2 {
		t.Fatalf("workspace migration version after rollback = %d, err = %v", version, err)
	}

	if _, err := raw.Exec("DROP TABLE project_decisions_fts"); err != nil {
		t.Fatal(err)
	}
	db, err = sqlite.Open(path, sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("retry backfill: %v", err)
	}
	defer db.Close()
	if err := db.QueryRow("SELECT content FROM project_decisions_fts WHERE project_decisions_fts MATCH 'restored'").Scan(&content); err != nil || content != "restored decision" {
		t.Fatalf("index after retry = %q, err = %v", content, err)
	}
}

// TestConcurrentOpenWithoutMarker verifies that concurrent opens of the same
// database file without a version marker leave a consistent migration record.
func TestConcurrentOpenWithoutMarker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "concurrent-no-marker.db")
	seed, err := sqlite.Open(path, sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := seed.Exec(`
DELETE FROM schema_migrations;
CREATE TABLE migration_audit (version INTEGER NOT NULL);
CREATE TRIGGER audit_migration AFTER INSERT ON schema_migrations
BEGIN INSERT INTO migration_audit VALUES (NEW.version); END;
`); err != nil {
		t.Fatal(err)
	}
	if err := seed.Close(); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errors := make([]error, 5)

	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			db, err := sqlite.Open(path, sqlite.ScopeWorkspace)
			if err != nil {
				errors[id] = fmt.Errorf("open %d: %w", id, err)
				return
			}
			defer db.Close()

			// Verify the version marker is set
			var version int
			if err := db.QueryRow("SELECT version FROM schema_migrations WHERE scope = 'workspace'").Scan(&version); err != nil {
				errors[id] = fmt.Errorf("read version %d: %w", id, err)
				return
			}
			if version < 1 {
				errors[id] = fmt.Errorf("version %d < 1: %d", id, version)
			}
		}(i)
	}

	wg.Wait()

	for i, err := range errors {
		if err != nil {
			t.Errorf("goroutine %d: %v", i, err)
		}
	}

	// Final verification: open the database and check marker is consistent
	db, err := sqlite.Open(path, sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("final open: %v", err)
	}
	defer db.Close()

	var version int
	if err := db.QueryRow("SELECT version FROM schema_migrations WHERE scope = 'workspace'").Scan(&version); err != nil {
		t.Fatalf("final version read: %v", err)
	}
	if version < 1 {
		t.Fatalf("final version < 1: %d", version)
	}
	var runs int
	if err := db.QueryRow("SELECT COUNT(*) FROM migration_audit").Scan(&runs); err != nil || runs != 1 {
		t.Fatalf("migration claims = %d, err = %v", runs, err)
	}
}

// TestKnowledgeBackfillSkippedOnReopen verifies the knowledge scope also
// skips backfill on re-open.
func TestKnowledgeBackfillSkippedOnReopen(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "kn-backfill.db")

	// First open
	db, err := sqlite.OpenWithConfig(sqlite.Config{Path: dbPath, Scope: sqlite.ScopeKnowledge})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	// Insert a topic and item
	ctx := context.Background()
	_, err = db.ExecContext(ctx, `
INSERT INTO knowledge_topics (id, name, slug, category, description, created_at)
VALUES ('t1', 'Go', 'go', 'language', '', CURRENT_TIMESTAMP)`)
	if err != nil {
		t.Fatalf("insert topic: %v", err)
	}
	_, err = db.ExecContext(ctx, `
INSERT INTO knowledge_items (id, topic_id, kind, title, source_url, payload, score, created_at, updated_at)
VALUES ('i1', 't1', 'doc', 'Go docs', 'https://go.dev', '{"content":"concurrency"}', 0, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	if err != nil {
		t.Fatalf("insert item: %v", err)
	}

	// Verify FTS populated via trigger
	var ftsCount int
	err = db.QueryRow("SELECT COUNT(*) FROM knowledge_items_fts").Scan(&ftsCount)
	if err != nil {
		t.Fatalf("count fts: %v", err)
	}
	if ftsCount != 1 {
		t.Fatalf("expected 1 fts row, got %d", ftsCount)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Re-open: should skip backfill
	db2, err := sqlite.OpenWithConfig(sqlite.Config{Path: dbPath, Scope: sqlite.ScopeKnowledge})
	if err != nil {
		t.Fatalf("re-open: %v", err)
	}
	defer db2.Close()

	err = db2.QueryRow("SELECT COUNT(*) FROM knowledge_items_fts").Scan(&ftsCount)
	if err != nil {
		t.Fatalf("count fts after re-open: %v", err)
	}
	if ftsCount != 1 {
		t.Fatalf("expected 1 fts row after re-open, got %d", ftsCount)
	}
}

func BenchmarkAuditWorkspaceReopen(b *testing.B) {
	for _, rows := range []int{0, 100, 1000, 5000} {
		b.Run(fmt.Sprint(rows), func(b *testing.B) {
			path := filepath.Join(b.TempDir(), "workspace.db")
			db, err := sqlite.Open(path, sqlite.ScopeWorkspace)
			if err != nil {
				b.Fatal(err)
			}
			if _, err := db.Exec(`WITH RECURSIVE seq(i) AS (
				SELECT 1 WHERE ? > 0 UNION ALL SELECT i+1 FROM seq WHERE i < ?
			) INSERT INTO project_decisions(id, category, title, payload, updated_at)
			SELECT printf('decision-%d',i), 'decision', 'Example', '{"content":"example decision"}', CURRENT_TIMESTAMP FROM seq`, rows, rows); err != nil {
				b.Fatal(err)
			}
			if err := db.Close(); err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				db, err := sqlite.Open(path, sqlite.ScopeWorkspace)
				if err != nil {
					b.Fatal(err)
				}
				if err := db.Close(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestLegacyKnowledgeMigrationRollsBackOnCorruptPayload(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "corrupt-legacy.db")

	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	if _, err := rawDB.Exec(`CREATE TABLE knowledge_community_gotchas (query TEXT PRIMARY KEY, score INTEGER NOT NULL DEFAULT 0, payload TEXT NOT NULL, updated_at TIMESTAMP NOT NULL);`); err != nil {
		_ = rawDB.Close()
		t.Fatalf("create legacy table: %v", err)
	}
	if _, err := rawDB.Exec(`INSERT INTO knowledge_community_gotchas (query, score, payload, updated_at) VALUES ('valid', 10, '{"title":"ok","source_url":"https://example.com"}', CURRENT_TIMESTAMP), ('bad', 1, '{not-json', CURRENT_TIMESTAMP);`); err != nil {
		_ = rawDB.Close()
		t.Fatalf("seed legacy rows: %v", err)
	}
	_ = rawDB.Close()

	if db, err := sqlite.Open(dbPath, sqlite.ScopeKnowledge); err == nil {
		_ = db.Close()
		t.Fatal("expected migration error for corrupt JSON payload, got nil")
	}

	// Legacy table and rows must remain intact after rollback.
	verifyDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("reopen raw db: %v", err)
	}
	defer verifyDB.Close()

	var legacyCount, migratedCount int
	if err := verifyDB.QueryRow("SELECT COUNT(*) FROM knowledge_community_gotchas;").Scan(&legacyCount); err != nil {
		t.Fatalf("legacy table missing after rollback: %v", err)
	}
	if legacyCount != 2 {
		t.Fatalf("expected 2 legacy rows preserved after rollback, got %d", legacyCount)
	}
	if err := verifyDB.QueryRow("SELECT COUNT(*) FROM knowledge_items;").Scan(&migratedCount); err != nil {
		t.Fatalf("query knowledge_items after rollback: %v", err)
	}
	if migratedCount != 0 {
		t.Fatalf("expected 0 items in knowledge_items after rollback, got %d", migratedCount)
	}
}
