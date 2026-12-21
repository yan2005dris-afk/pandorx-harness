package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	_ "modernc.org/sqlite"
)

const (
	defaultBusyTimeout = 5000 // milliseconds

	// currentSchemaVersion is the knowledge-scope schema version.
	currentSchemaVersion   = 1  // knowledge schema
	workspaceSchemaVersion = 23 // pending human answer marker; v22 per-job execution budget; v21 checkpoint answer command identity; v20 chat message sequence; v19 execution run table; v18 refinement approval ledger; v17 per-job execution timeout; v16 child batch ledger and budget lines; v15 required capabilities; v14 provider cooldowns and event detail; v13 task revision; v12 scheduler capacity indexes; v11 priority; v10 cancel reason
)

// WorkspaceSchemaVersion is the workspace schema version this binary expects.
// Opening a workspace database read-write migrates it to this version; a
// read-only consumer must check it instead of migrating (see task show --db).
func WorkspaceSchemaVersion() int { return workspaceSchemaVersion }

// DatabaseScope identifies which SQLite schema should be initialized.
type DatabaseScope string

const (
	ScopeWorkspace DatabaseScope = "workspace"
	ScopeKnowledge DatabaseScope = "knowledge"
)

// Config holds parameters for opening a SQLite database.
type Config struct {
	Path        string
	Scope       DatabaseScope
	BusyTimeout int
	// Tuning is the connection-level tuning. Nil applies
	// DefaultSQLiteTuning; a zero value reproduces the untuned behavior so a
	// measurement can compare before and after.
	Tuning *SQLiteTuning
}

// SQLiteTuning is the connection-level tuning of a file database. A zero
// field is not applied: &SQLiteTuning{} asks for nothing, which is how the
// "before" of a measurement is reproduced.
type SQLiteTuning struct {
	// CacheSizeKiB is the page cache in KiB (SQLite's negative cache_size).
	CacheSizeKiB int
	// MMapSize is the read-only memory-map window in bytes.
	MMapSize int64
	// TempStore is where temporary tables live: MEMORY or FILE.
	TempStore string
}

// DefaultSQLiteTuning is the documented tuning of the harness: a 64 MiB page
// cache, a 256 MiB read-only mmap window and temporary tables in memory. They
// are per-connection hints: SQLite ignores a window it cannot map and the
// database content never changes.
func DefaultSQLiteTuning() SQLiteTuning {
	return SQLiteTuning{CacheSizeKiB: 64 * 1024, MMapSize: 256 << 20, TempStore: "MEMORY"}
}

// validate rejects values that would not be a plain PRAGMA argument. The
// tuning travels in the connection string, so a free-form value could inject
// another parameter.
func (t SQLiteTuning) validate() error {
	if t.CacheSizeKiB < 0 || t.MMapSize < 0 {
		return fmt.Errorf("sqlite: tuning sizes cannot be negative")
	}
	switch t.TempStore {
	case "", "MEMORY", "FILE":
		return nil
	}
	return fmt.Errorf("sqlite: temp_store %q is not MEMORY or FILE", t.TempStore)
}

// resolveTuning returns the tuning to apply: the explicit one, or the default.
func resolveTuning(t *SQLiteTuning) SQLiteTuning {
	if t != nil {
		return *t
	}
	return DefaultSQLiteTuning()
}

// applyTuning appends the tuning PRAGMAs to a connection string. mmap is
// skipped for an in-memory database, which has no file to map.
func applyTuning(pragmas []string, tuning SQLiteTuning, fileBacked bool) []string {
	if tuning.CacheSizeKiB > 0 {
		pragmas = append(pragmas, fmt.Sprintf("_pragma=cache_size(-%d)", tuning.CacheSizeKiB))
	}
	if tuning.MMapSize > 0 && fileBacked {
		pragmas = append(pragmas, fmt.Sprintf("_pragma=mmap_size(%d)", tuning.MMapSize))
	}
	if tuning.TempStore != "" {
		pragmas = append(pragmas, "_pragma=temp_store("+tuning.TempStore+")")
	}
	return pragmas
}

// DB wraps an sql.DB with synchronization for single-writer safety if needed,
// though SQLite in WAL mode with SetMaxOpenConns tuned properly manages concurrency.
type DB struct {
	*sql.DB
	writeMu        sync.Mutex
	path           string
	existingAtOpen bool
	// readOnly marks a connection opened with OpenReadOnly: maintenance never
	// runs there.
	readOnly bool
}

// Open initializes and configures a SQLite database at the specified path.
// If the path is ":memory:", it opens an in-memory database.
// It sets WAL mode, busy timeout, and executes initial schema migrations.
// The default scope is ScopeWorkspace.
func Open(path string, scope ...DatabaseScope) (*DB, error) {
	var s DatabaseScope
	if len(scope) > 0 {
		s = scope[0]
	} else {
		s = ScopeWorkspace
	}
	return OpenWithConfig(Config{Path: path, Scope: s})
}

// OpenReadOnly opens an existing SQLite database for queries without creating
// its parent directory, changing journal mode, or applying schema migrations.
// SQLite's URI mode=ro prevents writes; query_only adds a connection-level
// guard against statements that attempt to modify the database.
func OpenReadOnly(path string) (*DB, error) {
	if path == "" {
		return nil, fmt.Errorf("sqlite: path is required")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("sqlite: read-only database %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("sqlite: read-only database %s is not a regular file", path)
	}

	uriPath := filepath.ToSlash(path)
	if volume := filepath.VolumeName(path); len(volume) == 2 && volume[1] == ':' && filepath.IsAbs(path) {
		uriPath = "/" + uriPath
	}
	uri := url.URL{Scheme: "file", Path: uriPath}
	query := url.Values{}
	query.Set("mode", "ro")
	query.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", defaultBusyTimeout))
	query.Add("_pragma", "query_only(ON)")
	for _, pragma := range applyTuning(nil, DefaultSQLiteTuning(), true) {
		query.Add("_pragma", strings.TrimPrefix(pragma, "_pragma="))
	}
	uri.RawQuery = query.Encode()

	sqlDB, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, fmt.Errorf("sqlite: open read-only %s: %w", path, err)
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)

	db := &DB{DB: sqlDB, path: path, readOnly: true}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("sqlite: connect read-only %s: %w", path, err)
	}
	warnReadOnlyWorkspaceMigrationPending(ctx, db)
	return db, nil
}

// warnReadOnlyWorkspaceMigrationPending reports a pending workspace migration
// without changing the read-only database. CLI warnings in this codebase are
// written to stderr so the caller can continue reading legacy data.
func warnReadOnlyWorkspaceMigrationPending(ctx context.Context, db *DB) {
	hasWorkspaceSchema, err := db.tableExists(ctx, "project_decisions")
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not inspect project memory schema in read-only mode: %v; continuing without migration\n", err)
		return
	}
	if !hasWorkspaceSchema {
		return
	}
	hasMigrations, err := db.tableExists(ctx, "schema_migrations")
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not inspect workspace schema version in read-only mode: %v; continuing without migration\n", err)
		return
	}
	version := 0
	if hasMigrations {
		version, err = db.schemaVersion(ctx, string(ScopeWorkspace))
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: could not read workspace schema version in read-only mode: %v; continuing without migration\n", err)
			return
		}
	}
	if version < workspaceSchemaVersion {
		fmt.Fprintf(os.Stderr, "warning: workspace database schema version %d is older than %d; read-only mode will not migrate it, continuing with legacy data\n", version, workspaceSchemaVersion)
	}
}

// OpenReadWrite opens an existing SQLite database without applying schema migrations.
func OpenReadWrite(path string) (*DB, error) {
	if path == "" {
		return nil, fmt.Errorf("sqlite: path is required")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("sqlite: read-write database %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("sqlite: read-write database %s is not a regular file", path)
	}

	uri := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	query := url.Values{}
	query.Set("mode", "rw")
	query.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", defaultBusyTimeout))
	for _, pragma := range applyTuning(nil, DefaultSQLiteTuning(), true) {
		query.Add("_pragma", strings.TrimPrefix(pragma, "_pragma="))
	}
	uri.RawQuery = query.Encode()
	sqlDB, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, fmt.Errorf("sqlite: open read-write %s: %w", path, err)
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	db := &DB{DB: sqlDB, path: path}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("sqlite: connect read-write %s: %w", path, err)
	}
	return db, nil
}

// OpenWithConfig initializes and configures a SQLite database with the given Config.
// If cfg.Scope is empty, it defaults to ScopeWorkspace.
func OpenWithConfig(cfg Config) (*DB, error) {
	if cfg.Path == "" {
		return nil, fmt.Errorf("sqlite: path is required")
	}

	if cfg.Scope == "" {
		cfg.Scope = ScopeWorkspace
	}

	existingAtOpen := false
	if cfg.Path != ":memory:" {
		info, err := os.Stat(cfg.Path)
		if err == nil {
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("sqlite: database path %s is not a regular file", cfg.Path)
			}
			existingAtOpen = true
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("sqlite: inspect database path %s: %w", cfg.Path, err)
		}
		if err := os.MkdirAll(filepath.Dir(cfg.Path), 0o755); err != nil {
			return nil, fmt.Errorf("sqlite: mkdir %s: %w", filepath.Dir(cfg.Path), err)
		}
	}

	busyTimeout := defaultBusyTimeout
	if cfg.BusyTimeout > 0 {
		busyTimeout = cfg.BusyTimeout
	}
	tuning := resolveTuning(cfg.Tuning)
	if err := tuning.validate(); err != nil {
		return nil, err
	}

	pragmas := []string{
		fmt.Sprintf("_pragma=busy_timeout(%d)", busyTimeout),
		"_pragma=journal_mode(WAL)",
		"_pragma=foreign_keys(ON)",
		"_pragma=synchronous(NORMAL)",
	}
	pragmas = applyTuning(pragmas, tuning, cfg.Path != ":memory:")
	dsn := cfg.Path + "?" + strings.Join(pragmas, "&")
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("sqlite: open %s: %w", cfg.Path, err)
	}

	sqlDB.SetMaxOpenConns(10)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxLifetime(1 * time.Hour)

	db := &DB{DB: sqlDB, path: cfg.Path, existingAtOpen: existingAtOpen}

	if err := db.initSchema(cfg.Scope); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("sqlite: init schema: %w", err)
	}

	return db, nil
}

func (db *DB) initSchema(scope DatabaseScope) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if scope == ScopeWorkspace && db.existingAtOpen {
		version := 0
		hasMigrations, err := db.tableExists(ctx, "schema_migrations")
		if err != nil {
			return fmt.Errorf("sqlite: check workspace migration table: %w", err)
		}
		if hasMigrations {
			version, err = db.schemaVersion(ctx, string(scope))
			if err != nil {
				return err
			}
		}
		if version < workspaceSchemaVersion {
			if _, err := db.backupWorkspaceMemoryDatabase(); err != nil {
				return fmt.Errorf("sqlite: back up workspace before memory migration: %w", err)
			}
		}
	}

	var ddl string
	switch scope {
	case ScopeWorkspace:
		ddl = workspaceSchemaDDL
	case ScopeKnowledge:
		ddl = knowledgeSchemaDDL
	default:
		return fmt.Errorf("sqlite: unknown scope %q", scope)
	}

	// Run legacy migrations before DDL (they may create tables the DDL expects)
	if scope == ScopeWorkspace {
		if err := db.migrateDelegationJobsSchema(ctx); err != nil {
			return err
		}
	}

	if _, err := db.ExecContext(ctx, ddl); err != nil {
		return err
	}

	// Create the schema_migrations table if it doesn't exist
	if err := db.ensureSchemaMigrationsTable(ctx); err != nil {
		return err
	}

	// Check current version for this scope
	currentVersion, err := db.schemaVersion(ctx, string(scope))
	if err != nil {
		return err
	}

	// If already at the current version, skip backfill entirely
	targetVersion := currentSchemaVersion
	if scope == ScopeWorkspace {
		targetVersion = workspaceSchemaVersion
	}
	if currentVersion >= targetVersion {
		if scope == ScopeWorkspace {
			return db.ensureMemoryMigrationSnapshot(ctx, memoryLifecycleMigrationVersion)
		}
		return nil
	}

	// Run legacy knowledge migration BEFORE the backfill transaction to avoid
	// nested WithTx calls that would deadlock on writeMu.
	if scope == ScopeKnowledge {
		if err := db.migrateLegacyKnowledgeTables(ctx); err != nil {
			return err
		}
	}

	// Claim the version with a write before rebuilding. A concurrent opener
	// can win after our read above; the conditional write then skips the work.
	// The marker is rolled back if any rebuild fails.
	var memorySnapshot []projectMemoryReviewSnapshot
	memoryMigrationApplied := false
	err = db.WithTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
INSERT INTO schema_migrations (scope, version) VALUES (?, ?)
ON CONFLICT (scope) DO UPDATE SET version = excluded.version
WHERE schema_migrations.version < excluded.version;`, string(scope), targetVersion)
		if err != nil {
			return err
		}
		claimed, err := result.RowsAffected()
		if err != nil || claimed == 0 {
			return err
		}
		if scope == ScopeWorkspace && currentVersion < memoryLifecycleMigrationVersion {
			memorySnapshot, err = migrateProjectMemoryLifecycleTx(ctx, tx)
			if err != nil {
				return err
			}
			memoryMigrationApplied = true
		}
		if scope == ScopeWorkspace && currentVersion < legacyMemoryRemovalVersion {
			if err := migrateLegacyMemoryTablesTx(ctx, tx, db.path); err != nil {
				return err
			}
		}
		if scope == ScopeWorkspace && currentVersion < workspaceSchemaVersion {
			if err := migrateDelegationAttemptsTx(ctx, tx); err != nil {
				return err
			}
			if err := migrateDelegationChildDecisionsTx(ctx, tx); err != nil {
				return err
			}
			if err := migrateProjectMemoryRankingTx(ctx, tx); err != nil {
				return err
			}
			if err := migrateDelegationGroupEventsTx(ctx, tx); err != nil {
				return err
			}
			if err := dropLegacyDelegationGroupStateTriggersTx(ctx, tx); err != nil {
				return err
			}
			if err := migrateTaskRevisionTx(ctx, tx); err != nil {
				return err
			}
			if err := migrateChatMessageSequenceTx(ctx, tx); err != nil {
				return err
			}
			if err := migrateDelegationCheckpointAnswerTx(ctx, tx); err != nil {
				return err
			}
			if err := migrateDelegationHumanAnswerPendingTx(ctx, tx); err != nil {
				return err
			}
		}
		switch scope {
		case ScopeWorkspace:
			if err := bulkRebuildFTSWorkspace(ctx, tx); err != nil {
				return err
			}
		case ScopeKnowledge:
			if err := bulkRebuildFTSKnowledge(ctx, tx); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if scope == ScopeWorkspace {
		if memoryMigrationApplied {
			if err := db.writeMemoryMigrationSnapshot(memoryLifecycleMigrationVersion, memorySnapshot); err != nil {
				return fmt.Errorf("sqlite: publish committed memory migration snapshot: %w", err)
			}
		} else if err := db.ensureMemoryMigrationSnapshot(ctx, memoryLifecycleMigrationVersion); err != nil {
			return err
		}
	}
	return nil
}

// migrateDelegationAttemptsTx extends A13's claim identity rows with the
// per-attempt lifecycle snapshot. Existing rows retain their identity and
// generation; fields that cannot be recovered safely remain unknown/null.
func migrateDelegationAttemptsTx(ctx context.Context, tx *sql.Tx) error {
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'delegation_attempts'`).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(delegation_attempts)`)
	if err != nil {
		return err
	}
	columns := make(map[string]bool)
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var defaultValue *string
		if err := rows.Scan(&cid, &name, &typ, &notnull, &defaultValue, &pk); err != nil {
			_ = rows.Close()
			return err
		}
		columns[name] = true
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	additions := []struct {
		name string
		ddl  string
	}{
		{"attempt_number", `ALTER TABLE delegation_attempts ADD COLUMN attempt_number INTEGER NOT NULL DEFAULT 0 CHECK (attempt_number >= 0)`},
		{"provider", `ALTER TABLE delegation_attempts ADD COLUMN provider TEXT`},
		{"model", `ALTER TABLE delegation_attempts ADD COLUMN model TEXT`},
		{"state", `ALTER TABLE delegation_attempts ADD COLUMN state TEXT NOT NULL DEFAULT 'legacy_unknown' CHECK (state IN ('legacy_unknown', 'claimed', 'running', 'paused', 'succeeded', 'failed', 'cancelled', 'expired', 'skipped', 'lease_lost'))`},
		{"started_at", `ALTER TABLE delegation_attempts ADD COLUMN started_at TIMESTAMP`},
		{"finished_at", `ALTER TABLE delegation_attempts ADD COLUMN finished_at TIMESTAMP`},
		{"result_code", `ALTER TABLE delegation_attempts ADD COLUMN result_code TEXT`},
		{"error_code", `ALTER TABLE delegation_attempts ADD COLUMN error_code TEXT`},
		{"lineage_id", `ALTER TABLE delegation_attempts ADD COLUMN lineage_id TEXT`},
		{"step_id", `ALTER TABLE delegation_attempts ADD COLUMN step_id TEXT`},
	}
	for _, addition := range additions {
		if columns[addition.name] {
			continue
		}
		if _, err := tx.ExecContext(ctx, addition.ddl); err != nil {
			return fmt.Errorf("sqlite: add delegation_attempts.%s: %w", addition.name, err)
		}
	}
	if !columns["attempt_number"] {
		if _, err := tx.ExecContext(ctx, `UPDATE delegation_attempts SET attempt_number = lease_generation WHERE attempt_number = 0`); err != nil {
			return fmt.Errorf("sqlite: backfill delegation attempt numbers: %w", err)
		}
	}
	var invalidNumbers int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM delegation_attempts WHERE attempt_number <= 0`).Scan(&invalidNumbers); err != nil {
		return err
	}
	if invalidNumbers > 0 {
		return fmt.Errorf("sqlite: delegation_attempts has %d rows without a positive attempt number", invalidNumbers)
	}
	for _, stmt := range []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_delegation_attempts_job_number ON delegation_attempts(job_id, attempt_number)`,
		`CREATE INDEX IF NOT EXISTS idx_delegation_attempts_job ON delegation_attempts(job_id, attempt_number DESC)`,
	} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("sqlite: index delegation attempts: %w", err)
		}
	}
	return nil
}

// migrateDelegationChildDecisionsTx upgrades the batch ledger to v16: typed
// mode and sealed results. Existing rows keep the pandorx default and no seal.
func migrateDelegationChildDecisionsTx(ctx context.Context, tx *sql.Tx) error {
	hasTable, err := tableExistsTx(ctx, tx, "delegation_child_decisions")
	if err != nil || !hasTable {
		return err
	}
	additions := []struct {
		name string
		ddl  string
	}{
		{"mode", `ALTER TABLE delegation_child_decisions ADD COLUMN mode TEXT NOT NULL DEFAULT 'pandorx' CHECK (mode IN ('pandorx', 'native'))`},
		{"results_json", `ALTER TABLE delegation_child_decisions ADD COLUMN results_json TEXT`},
	}
	for _, addition := range additions {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('delegation_child_decisions') WHERE name = ?`, addition.name).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, addition.ddl); err != nil {
			return fmt.Errorf("sqlite: add delegation_child_decisions.%s: %w", addition.name, err)
		}
	}
	return nil
}

func dropLegacyDelegationGroupStateTriggersTx(ctx context.Context, tx *sql.Tx) error {
	for _, trigger := range []string{"trg_delegation_group_job_insert", "trg_delegation_group_job_state"} {
		if _, err := tx.ExecContext(ctx, `DROP TRIGGER IF EXISTS `+trigger); err != nil {
			return err
		}
	}
	return nil
}

// migrateTaskRevisionTx upgrades the PDD board to schema v13: the per-task
// revision counter from ADR 0033 (existing rows stay at 0, no backfill) and
// the UNIQUE(task_id, seq) key subtask reconciliation relies on. It refuses
// to drop or merge duplicate subtasks; the operator must resolve them.
func migrateTaskRevisionTx(ctx context.Context, tx *sql.Tx) error {
	hasTasks, err := tableExistsTx(ctx, tx, "tasks")
	if err != nil {
		return err
	}
	if hasTasks {
		var hasRevision int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('tasks') WHERE name = 'revision'`).Scan(&hasRevision); err != nil {
			return err
		}
		if hasRevision == 0 {
			if _, err := tx.ExecContext(ctx, `ALTER TABLE tasks ADD COLUMN revision INTEGER NOT NULL DEFAULT 0`); err != nil {
				return fmt.Errorf("sqlite: add tasks.revision: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_tasks_status ON tasks(status, updated_at DESC)`); err != nil {
			return fmt.Errorf("sqlite: index tasks: %w", err)
		}
	}

	hasSubtasks, err := tableExistsTx(ctx, tx, "subtasks")
	if err != nil {
		return err
	}
	if !hasSubtasks {
		return nil
	}
	var duplicates int
	if err := tx.QueryRowContext(ctx, `
SELECT COUNT(*) FROM (
    SELECT task_id, seq FROM subtasks GROUP BY task_id, seq HAVING COUNT(*) > 1
)`).Scan(&duplicates); err != nil {
		return err
	}
	if duplicates > 0 {
		return fmt.Errorf("sqlite: subtasks has %d duplicate (task_id, seq) groups; resolve them before upgrading to workspace schema v13", duplicates)
	}
	for _, stmt := range []string{
		`CREATE INDEX IF NOT EXISTS idx_subtasks_task ON subtasks(task_id, seq)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_subtasks_task_seq ON subtasks(task_id, seq)`,
	} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("sqlite: index PDD board: %w", err)
		}
	}
	return nil
}

// migrateChatMessageSequenceTx upgrades chat persistence to v20 (ADR 0041 D4):
// chat_messages gains a per-session sequence and an index for ordered reads.
// Existing rows are backfilled from the order readers used before the sequence
// existed, (created_at, id); ids, payloads and sessions are untouched. The
// add-column, the backfill and the index run in the workspace migration
// transaction, so a failure rolls all three back and a second run is a no-op.
func migrateChatMessageSequenceTx(ctx context.Context, tx *sql.Tx) error {
	hasTable, err := tableExistsTx(ctx, tx, "chat_messages")
	if err != nil || !hasTable {
		return err
	}
	var hasSeq int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('chat_messages') WHERE name = 'seq'`).Scan(&hasSeq); err != nil {
		return fmt.Errorf("sqlite: inspect chat message sequence: %w", err)
	}
	if hasSeq == 0 {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE chat_messages ADD COLUMN seq INTEGER`); err != nil {
			return fmt.Errorf("sqlite: add chat_messages.seq: %w", err)
		}
	}
	// Rows that already have a sequence keep it and rank before the rest, so a
	// re-run never rewrites an assigned sequence.
	if _, err := tx.ExecContext(ctx, `
WITH ranked AS (
    SELECT session_id, id, ROW_NUMBER() OVER (
        PARTITION BY session_id
        ORDER BY CASE WHEN seq IS NULL THEN 1 ELSE 0 END, seq, created_at, id
    ) AS rn
    FROM chat_messages
)
UPDATE chat_messages
SET seq = (SELECT rn FROM ranked WHERE ranked.session_id = chat_messages.session_id AND ranked.id = chat_messages.id)
WHERE seq IS NULL;`); err != nil {
		return fmt.Errorf("sqlite: backfill chat_messages.seq: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_chat_messages_session_seq ON chat_messages(session_id, seq)`); err != nil {
		return fmt.Errorf("sqlite: index chat message sequence: %w", err)
	}
	return nil
}

// migrateDelegationCheckpointAnswerTx upgrades delegation_jobs to v21 (ADR
// 0042 D2/D3): one input checkpoint identity and one answer command per pause.
// The columns are nullable so legacy rows keep reading and a paused Job from an
// older binary derives its identity on the first answer. Each addition is
// guarded by its name, so a re-run or a half-migrated file is a no-op.
func migrateDelegationCheckpointAnswerTx(ctx context.Context, tx *sql.Tx) error {
	for _, column := range []struct{ name, ddl string }{
		{"checkpoint_id", `ALTER TABLE delegation_jobs ADD COLUMN checkpoint_id TEXT`},
		{"answer_command_id", `ALTER TABLE delegation_jobs ADD COLUMN answer_command_id TEXT`},
		{"answered_by", `ALTER TABLE delegation_jobs ADD COLUMN answered_by TEXT`},
		{"answered_at", `ALTER TABLE delegation_jobs ADD COLUMN answered_at TIMESTAMP`},
	} {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = ?`, column.name).Scan(&exists); err != nil {
			return fmt.Errorf("sqlite: inspect delegation_jobs.%s: %w", column.name, err)
		}
		if exists > 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, column.ddl); err != nil {
			return fmt.Errorf("sqlite: add delegation_jobs.%s: %w", column.name, err)
		}
	}
	return nil
}

// migrateDelegationHumanAnswerPendingTx upgrades delegation_jobs to v23
// (A32.3): a queued Job resumed by an applied human answer carries a durable
// marker so the queue TTL cannot discard the answer before a worker consumes
// it. The column is additive; the one-time backfill is conservative and only
// covers rows that are queued with an applied answer and no scheduled retry, so
// it can over-protect a row but never discards an answer.
func migrateDelegationHumanAnswerPendingTx(ctx context.Context, tx *sql.Tx) error {
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'human_answer_pending'`).Scan(&exists); err != nil {
		return fmt.Errorf("sqlite: inspect delegation_jobs.human_answer_pending: %w", err)
	}
	if exists > 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE delegation_jobs ADD COLUMN human_answer_pending INTEGER NOT NULL DEFAULT 0`); err != nil {
		return fmt.Errorf("sqlite: add delegation_jobs.human_answer_pending: %w", err)
	}
	// A pending answer is queued with its command recorded and no retry date:
	// the claim that produced the pause cleared next_attempt_at, and only a
	// later retry sets it again. The predicate can over-protect a row resumed by
	// a child batch that still carries an old command id, but it never discards
	// an answer.
	if _, err := tx.ExecContext(ctx, `UPDATE delegation_jobs
		SET human_answer_pending = 1
		WHERE state = 'queued' AND answer_command_id IS NOT NULL AND next_attempt_at IS NULL`); err != nil {
		return fmt.Errorf("sqlite: backfill delegation_jobs.human_answer_pending: %w", err)
	}
	return nil
}

func migrateProjectMemoryRankingTx(ctx context.Context, tx *sql.Tx) error {
	columns := map[string]bool{}
	rows, err := tx.QueryContext(ctx, "PRAGMA table_info(project_decisions)")
	if err != nil {
		return err
	}
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &typ, &notnull, &defaultValue, &pk); err != nil {
			rows.Close()
			return err
		}
		columns[name] = true
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, column := range []struct{ name, ddl string }{
		{"importance", "ALTER TABLE project_decisions ADD COLUMN importance REAL NOT NULL DEFAULT 0.5"},
		{"access_count", "ALTER TABLE project_decisions ADD COLUMN access_count INTEGER NOT NULL DEFAULT 0"},
		{"last_accessed_at", "ALTER TABLE project_decisions ADD COLUMN last_accessed_at TIMESTAMP"},
	} {
		if !columns[column.name] {
			if _, err := tx.ExecContext(ctx, column.ddl); err != nil {
				return err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, "DROP TRIGGER IF EXISTS trg_project_decisions_au"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE project_decisions SET
 importance = COALESCE(json_extract(payload, '$.importance'), CASE category
   WHEN 'decision' THEN 0.8 WHEN 'constraint' THEN 0.9 WHEN 'convention' THEN 0.7
   WHEN 'gotcha' THEN 0.7 WHEN 'proposal' THEN 0.4 WHEN 'git_profile' THEN 0.9 ELSE 0.3 END),
 access_count = COALESCE(json_extract(payload, '$.access_count'), 0),
 last_accessed_at = json_extract(payload, '$.last_accessed_at')
WHERE json_valid(payload);`); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `CREATE TRIGGER trg_project_decisions_au AFTER UPDATE ON project_decisions BEGIN
    DELETE FROM project_decisions_fts WHERE id = OLD.id;
    INSERT INTO project_decisions_fts(id, title, content)
    VALUES (NEW.id, NEW.title, CASE WHEN json_valid(NEW.payload) THEN coalesce(json_extract(NEW.payload, '$.content'), '') ELSE '' END);
END;`)
	return err
}

func migrateDelegationGroupEventsTx(ctx context.Context, tx *sql.Tx) error {
	columns := map[string]bool{}
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(delegation_group_events)`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &typ, &notnull, &defaultValue, &pk); err != nil {
			rows.Close()
			return err
		}
		columns[name] = true
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if len(columns) == 0 {
		return nil
	}
	if columns["from_state"] && columns["actor"] && columns["cause_code"] && columns["lease_generation"] {
		if !columns["detail"] {
			if _, err := tx.ExecContext(ctx, `ALTER TABLE delegation_group_events ADD COLUMN detail TEXT`); err != nil {
				return fmt.Errorf("sqlite: add delegation_group_events.detail: %w", err)
			}
		}
		return nil
	}
	for _, trigger := range []string{"trg_delegation_group_job_insert", "trg_delegation_group_job_state"} {
		if _, err := tx.ExecContext(ctx, `DROP TRIGGER IF EXISTS `+trigger); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DROP INDEX IF EXISTS idx_delegation_group_events_group_cursor`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DROP INDEX IF EXISTS idx_delegation_group_events_job_cursor`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `ALTER TABLE delegation_group_events RENAME TO delegation_group_events_legacy`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE delegation_group_events (
		cursor INTEGER PRIMARY KEY AUTOINCREMENT, group_id TEXT, kind TEXT NOT NULL, job_id TEXT, ticket_id TEXT,
		from_state TEXT, state TEXT, lineage_id TEXT, actor TEXT, cause_code TEXT, lease_generation INTEGER,
		repository TEXT, pr_number INTEGER, pr_sha TEXT, pr_url TEXT, detail TEXT, created_at TIMESTAMP NOT NULL)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO delegation_group_events
		(cursor, group_id, kind, job_id, ticket_id, state, lineage_id, repository, pr_number, pr_sha, pr_url, created_at)
		SELECT cursor, group_id, kind, job_id, ticket_id, state, lineage_id, repository, pr_number, pr_sha, pr_url, created_at
		FROM delegation_group_events_legacy`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DROP TABLE delegation_group_events_legacy`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE INDEX idx_delegation_group_events_group_cursor ON delegation_group_events(group_id, cursor);
		CREATE INDEX idx_delegation_group_events_job_cursor ON delegation_group_events(job_id, cursor)`); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `CREATE TRIGGER IF NOT EXISTS trg_delegation_group_job_insert
AFTER INSERT ON delegation_jobs WHEN NEW.group_id IS NOT NULL AND NEW.group_id != '' BEGIN
 INSERT INTO delegation_group_events (group_id,kind,job_id,ticket_id,state,lineage_id,created_at)
 VALUES (NEW.group_id,'job_state',NEW.id,NEW.ticket_id,NEW.state,NEW.lineage_id,CURRENT_TIMESTAMP); END;
CREATE TRIGGER IF NOT EXISTS trg_delegation_group_job_state
AFTER UPDATE OF state ON delegation_jobs WHEN NEW.group_id IS NOT NULL AND NEW.group_id != '' AND NEW.state != OLD.state BEGIN
 INSERT INTO delegation_group_events (group_id,kind,job_id,ticket_id,state,lineage_id,created_at)
 VALUES (NEW.group_id,'job_state',NEW.id,NEW.ticket_id,NEW.state,NEW.lineage_id,CURRENT_TIMESTAMP); END;`)
	return err
}

// bulkRebuildFTSWorkspace truncates and rebuilds workspace FTS tables in bulk.
// This avoids the quadratic NOT EXISTS subquery on large tables.
func bulkRebuildFTSWorkspace(ctx context.Context, tx *sql.Tx) error {
	// Truncate existing FTS content to start fresh
	if _, err := tx.ExecContext(ctx, "DELETE FROM project_decisions_fts"); err != nil {
		return fmt.Errorf("truncate project_decisions_fts: %w", err)
	}
	// Bulk insert all project_decisions into FTS
	if _, err := tx.ExecContext(ctx, `
INSERT INTO project_decisions_fts(id, title, content)
SELECT d.id, d.title, CASE WHEN json_valid(d.payload) THEN coalesce(json_extract(d.payload, '$.content'), '') ELSE '' END
FROM project_decisions d;`); err != nil {
		return fmt.Errorf("backfill project_decisions_fts: %w", err)
	}

	return nil
}

// bulkRebuildFTSKnowledge truncates and rebuilds knowledge FTS tables in bulk.
func bulkRebuildFTSKnowledge(ctx context.Context, tx *sql.Tx) error {
	// Truncate existing FTS content
	if _, err := tx.ExecContext(ctx, "DELETE FROM knowledge_items_fts"); err != nil {
		return fmt.Errorf("truncate knowledge_items_fts: %w", err)
	}

	// Bulk insert all knowledge_items into FTS
	if _, err := tx.ExecContext(ctx, `
INSERT INTO knowledge_items_fts(id, title, content)
SELECT k.id, k.title, CASE WHEN json_valid(k.payload) THEN coalesce(
    json_extract(k.payload, '$.content'),
    trim(coalesce(json_extract(k.payload, '$.problem'), '') || ' ' || coalesce(json_extract(k.payload, '$.solution'), '')),
    ''
) ELSE '' END
FROM knowledge_items k;`); err != nil {
		return fmt.Errorf("backfill knowledge_items_fts: %w", err)
	}

	return nil
}

// ensureSchemaMigrationsTable creates the schema_migrations tracking table.
func (db *DB) ensureSchemaMigrationsTable(ctx context.Context) error {
	_, err := db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS schema_migrations (
    scope TEXT PRIMARY KEY,
    version INTEGER NOT NULL
);`)
	return err
}

// schemaVersion returns the current schema version for the given scope,
// or 0 if no migration has been recorded yet.
func (db *DB) schemaVersion(ctx context.Context, scope string) (int, error) {
	var version int
	err := db.QueryRowContext(ctx, `
SELECT version FROM schema_migrations WHERE scope = ?`, scope).Scan(&version)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return version, err
}

// SchemaVersion reports the recorded migration version for a scope, or 0 when
// no migration has been recorded. Read-only consumers use it to refuse a
// database whose shape they do not understand instead of migrating it.
func (db *DB) SchemaVersion(ctx context.Context, scope DatabaseScope) (int, error) {
	return db.schemaVersion(ctx, string(scope))
}

// migrateDelegationJobsSchema adds columns missing from older delegation job tables.
func (db *DB) migrateDelegationJobsSchema(ctx context.Context) error {
	exists, err := db.tableExists(ctx, "delegation_jobs")
	if err != nil || !exists {
		return err
	}

	rows, err := db.QueryContext(ctx, "PRAGMA table_info(delegation_jobs)")
	if err != nil {
		return err
	}
	defer rows.Close()

	hasIdempotencyKey := false
	hasQuestion := false
	hasUserAnswer := false
	hasRequireReviewApproval := false
	hasQuestionDetails := false
	hasResultCode := false
	hasBaseBranch := false
	hasResume := false
	hasGroupID := false
	hasPhase := false
	hasLeaseGeneration := false
	hasQueuedAt := false
	hasStartedAt := false
	hasHeartbeatAt := false
	hasRequestHash := false
	hasMaxAttempts := false
	hasRetryCount := false
	hasNextAttemptAt := false
	hasLastErrorCode := false
	hasCancelReason := false
	hasPriority := false
	hasRequiredCapabilities := false
	hasBudgetLines := false
	hasExecutionTimeout := false
	hasMaxTokens := false
	hasMaxCostUSD := false
	hasMaxTurns := false
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt *string
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			return err
		}
		switch name {
		case "idempotency_key":
			hasIdempotencyKey = true
		case "question":
			hasQuestion = true
		case "user_answer":
			hasUserAnswer = true
		case "require_review_approval":
			hasRequireReviewApproval = true
		case "question_details":
			hasQuestionDetails = true
		case "result_code":
			hasResultCode = true
		case "base_branch":
			hasBaseBranch = true
		case "resume":
			hasResume = true
		case "group_id":
			hasGroupID = true
		case "phase":
			hasPhase = true
		case "lease_generation":
			hasLeaseGeneration = true
		case "queued_at":
			hasQueuedAt = true
		case "started_at":
			hasStartedAt = true
		case "heartbeat_at":
			hasHeartbeatAt = true
		case "request_hash":
			hasRequestHash = true
		case "max_attempts":
			hasMaxAttempts = true
		case "retry_count":
			hasRetryCount = true
		case "next_attempt_at":
			hasNextAttemptAt = true
		case "last_error_code":
			hasLastErrorCode = true
		case "cancel_reason":
			hasCancelReason = true
		case "priority":
			hasPriority = true
		case "required_capabilities":
			hasRequiredCapabilities = true
		case "budget_lines":
			hasBudgetLines = true
		case "execution_timeout_ms":
			hasExecutionTimeout = true
		case "max_tokens":
			hasMaxTokens = true
		case "max_cost_usd":
			hasMaxCostUSD = true
		case "max_turns":
			hasMaxTurns = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	if !hasIdempotencyKey {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN idempotency_key TEXT;"); err != nil {
			return err
		}
		_, _ = db.ExecContext(ctx, "CREATE INDEX IF NOT EXISTS idx_delegation_jobs_idempotency ON delegation_jobs(idempotency_key) WHERE idempotency_key IS NOT NULL;")
	}
	if !hasQuestion {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN question TEXT;"); err != nil {
			return err
		}
	}
	if !hasUserAnswer {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN user_answer TEXT;"); err != nil {
			return err
		}
	}
	if !hasRequireReviewApproval {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN require_review_approval INTEGER;"); err != nil {
			return err
		}
	}
	if !hasQuestionDetails {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN question_details TEXT"); err != nil {
			var count int
			if db.QueryRowContext(ctx, "SELECT count(*) FROM pragma_table_info('delegation_jobs') WHERE name='question_details'").Scan(&count) != nil || count == 0 {
				return err
			}
		}
	}
	if !hasResultCode {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN result_code TEXT;"); err != nil {
			// Another process may have migrated the workspace after the schema read.
			var count int
			checkErr := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'result_code'").Scan(&count)
			if checkErr != nil || count == 0 {
				return err
			}
		}
	}
	if !hasBaseBranch {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN base_branch TEXT;"); err != nil {
			var count int
			checkErr := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'base_branch'").Scan(&count)
			if checkErr != nil || count == 0 {
				return err
			}
		}
	}
	if !hasResume {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN resume INTEGER NOT NULL DEFAULT 0;"); err != nil {
			var count int
			checkErr := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'resume'").Scan(&count)
			if checkErr != nil || count == 0 {
				return err
			}
		}
	}
	if !hasPhase {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN phase TEXT NOT NULL DEFAULT '';"); err != nil {
			var count int
			checkErr := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'phase'").Scan(&count)
			if checkErr != nil || count == 0 {
				return err
			}
		}
	}
	if !hasGroupID {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN group_id TEXT;"); err != nil {
			var count int
			checkErr := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'group_id'").Scan(&count)
			if checkErr != nil || count == 0 {
				return err
			}
		}
	}
	if !hasLeaseGeneration {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN lease_generation INTEGER NOT NULL DEFAULT 0;"); err != nil {
			var count int
			checkErr := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'lease_generation'").Scan(&count)
			if checkErr != nil || count == 0 {
				return err
			}
		}
	}
	if !hasQueuedAt {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN queued_at TIMESTAMP;"); err != nil {
			var count int
			checkErr := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'queued_at'").Scan(&count)
			if checkErr != nil || count == 0 {
				return err
			}
		}
		// Existing jobs entered the queue when they were created.
		if _, err := db.ExecContext(ctx, "UPDATE delegation_jobs SET queued_at = created_at WHERE queued_at IS NULL;"); err != nil {
			return err
		}
	}
	if !hasStartedAt {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN started_at TIMESTAMP;"); err != nil {
			var count int
			checkErr := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'started_at'").Scan(&count)
			if checkErr != nil || count == 0 {
				return err
			}
		}
	}
	if !hasHeartbeatAt {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN heartbeat_at TIMESTAMP;"); err != nil {
			var count int
			checkErr := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'heartbeat_at'").Scan(&count)
			if checkErr != nil || count == 0 {
				return err
			}
		}
	}
	if !hasRequestHash {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN request_hash TEXT;"); err != nil {
			var count int
			checkErr := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'request_hash'").Scan(&count)
			if checkErr != nil || count == 0 {
				return err
			}
		}
	}
	if !hasMaxAttempts {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN max_attempts INTEGER NOT NULL DEFAULT 1;"); err != nil {
			return err
		}
	}
	if !hasRetryCount {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN retry_count INTEGER NOT NULL DEFAULT 0;"); err != nil {
			return err
		}
	}
	if !hasNextAttemptAt {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN next_attempt_at TIMESTAMP;"); err != nil {
			return err
		}
	}
	if !hasLastErrorCode {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN last_error_code TEXT;"); err != nil {
			return err
		}
	}
	if !hasCancelReason {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN cancel_reason TEXT;"); err != nil {
			// Another process may have migrated the workspace after the schema read.
			var count int
			checkErr := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'cancel_reason'").Scan(&count)
			if checkErr != nil || count == 0 {
				return err
			}
		}
	}
	if !hasPriority {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN priority INTEGER NOT NULL DEFAULT 0;"); err != nil {
			// Another process may have migrated the workspace after the schema read.
			var count int
			checkErr := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'priority'").Scan(&count)
			if checkErr != nil || count == 0 {
				return err
			}
		}
	}
	if !hasRequiredCapabilities {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN required_capabilities TEXT NOT NULL DEFAULT '[]';"); err != nil {
			// Another process may have migrated the workspace after the schema read.
			var count int
			checkErr := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'required_capabilities'").Scan(&count)
			if checkErr != nil || count == 0 {
				return err
			}
		}
	}
	if !hasBudgetLines {
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN budget_lines INTEGER NOT NULL DEFAULT 0;"); err != nil {
			// Another process may have migrated the workspace after the schema read.
			var count int
			checkErr := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'budget_lines'").Scan(&count)
			if checkErr != nil || count == 0 {
				return err
			}
		}
	}
	if !hasExecutionTimeout {
		// Existing jobs keep 0: no timeout is invented for work already queued.
		if _, err := db.ExecContext(ctx, "ALTER TABLE delegation_jobs ADD COLUMN execution_timeout_ms INTEGER NOT NULL DEFAULT 0;"); err != nil {
			// Another process may have migrated the workspace after the schema read.
			var count int
			checkErr := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = 'execution_timeout_ms'").Scan(&count)
			if checkErr != nil || count == 0 {
				return err
			}
		}
	}
	// The execution budget is additive and idempotent: legacy jobs keep the
	// zero budget (all limits disabled), never an invented cap.
	for _, column := range []struct {
		name string
		ddl  string
		has  bool
	}{
		{"max_tokens", "ALTER TABLE delegation_jobs ADD COLUMN max_tokens INTEGER NOT NULL DEFAULT 0;", hasMaxTokens},
		{"max_cost_usd", "ALTER TABLE delegation_jobs ADD COLUMN max_cost_usd REAL NOT NULL DEFAULT 0;", hasMaxCostUSD},
		{"max_turns", "ALTER TABLE delegation_jobs ADD COLUMN max_turns INTEGER NOT NULL DEFAULT 0;", hasMaxTurns},
	} {
		if column.has {
			continue
		}
		if _, err := db.ExecContext(ctx, column.ddl); err != nil {
			// Another process may have migrated the workspace after the schema read.
			var count int
			checkErr := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_info('delegation_jobs') WHERE name = ?", column.name).Scan(&count)
			if checkErr != nil || count == 0 {
				return err
			}
		}
	}
	// A UNIQUE index over idempotency_key needs unambiguous rows. Report the
	// duplicates instead of deleting jobs silently: the operator resolves them
	// and opens the workspace again.
	var duplicateKeys int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM (
			SELECT idempotency_key FROM delegation_jobs
			WHERE idempotency_key IS NOT NULL AND idempotency_key <> ''
			GROUP BY idempotency_key HAVING COUNT(*) > 1
		)`).Scan(&duplicateKeys); err != nil {
		return err
	}
	if duplicateKeys > 0 {
		return fmt.Errorf("sqlite: delegation_jobs has %d duplicated idempotency_key values; resolve them before upgrading", duplicateKeys)
	}
	return nil
}

func (db *DB) tableExists(ctx context.Context, name string) (bool, error) {
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?;", name).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

func tableExistsTx(ctx context.Context, tx *sql.Tx, name string) (bool, error) {
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?;", name).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

// migrateLegacyKnowledgeTables atomically migrates rows from retired
// knowledge_tech_docs and knowledge_community_gotchas tables into
// knowledge_items and drops the legacy tables when complete.
func (db *DB) migrateLegacyKnowledgeTables(ctx context.Context) error {
	hasDocs, err := db.tableExists(ctx, "knowledge_tech_docs")
	if err != nil {
		return fmt.Errorf("check legacy tech docs table: %w", err)
	}
	hasGotchas, err := db.tableExists(ctx, "knowledge_community_gotchas")
	if err != nil {
		return fmt.Errorf("check legacy gotchas table: %w", err)
	}
	if !hasDocs && !hasGotchas {
		return nil
	}

	return db.WithTx(ctx, func(tx *sql.Tx) error {
		if err := migrateLegacyTechDocsTx(ctx, tx); err != nil {
			return err
		}
		if err := migrateLegacyGotchasTx(ctx, tx); err != nil {
			return err
		}
		return nil
	})
}

func migrateLegacyTechDocsTx(ctx context.Context, tx *sql.Tx) error {
	exists, err := tableExistsTx(ctx, tx, "knowledge_tech_docs")
	if err != nil || !exists {
		return err
	}

	type legacyDocRow struct {
		libraryID  string
		technology string
		payload    string
		updatedAt  time.Time
	}
	rows, err := tx.QueryContext(ctx, "SELECT library_id, technology, payload, updated_at FROM knowledge_tech_docs;")
	if err != nil {
		return fmt.Errorf("query legacy tech docs: %w", err)
	}
	var docs []legacyDocRow
	for rows.Next() {
		var r legacyDocRow
		if err := rows.Scan(&r.libraryID, &r.technology, &r.payload, &r.updatedAt); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan legacy tech doc: %w", err)
		}
		docs = append(docs, r)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate legacy tech docs: %w", err)
	}
	if err := rows.Close(); err != nil {
		return err
	}

	for _, r := range docs {
		if strings.TrimSpace(r.libraryID) == "" {
			return fmt.Errorf("migrate legacy tech doc: empty library_id")
		}
		slug := normalizeKnowledgeSlug(r.technology)
		name := strings.TrimSpace(r.technology)
		if name == "" {
			name = "General"
		}
		topicID, err := ensureKnowledgeTopicTx(ctx, tx, slug, name, "library")
		if err != nil {
			return err
		}
		title := r.libraryID
		if strings.TrimSpace(r.technology) != "" {
			title = r.technology + " (" + r.libraryID + ")"
		}
		sourceURL := "https://" + strings.TrimPrefix(r.libraryID, "/")
		ts := r.updatedAt
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		const upsert = `
INSERT INTO knowledge_items (id, topic_id, kind, title, source_url, payload, score, created_at, updated_at)
VALUES (?, ?, 'doc', ?, ?, ?, 0, ?, ?)
ON CONFLICT(id) DO NOTHING;`
		if _, err := tx.ExecContext(ctx, upsert, "doc:"+r.libraryID, topicID, title, sourceURL, r.payload, ts, ts); err != nil {
			return fmt.Errorf("migrate legacy tech doc %q: %w", r.libraryID, err)
		}
	}

	if _, err := tx.ExecContext(ctx, "DROP TABLE knowledge_tech_docs;"); err != nil {
		return fmt.Errorf("drop legacy tech docs table: %w", err)
	}
	return nil
}

func migrateLegacyGotchasTx(ctx context.Context, tx *sql.Tx) error {
	exists, err := tableExistsTx(ctx, tx, "knowledge_community_gotchas")
	if err != nil || !exists {
		return err
	}

	type legacyGotchaRow struct {
		query     string
		score     int
		payload   string
		updatedAt time.Time
	}
	rows, err := tx.QueryContext(ctx, "SELECT query, score, payload, updated_at FROM knowledge_community_gotchas;")
	if err != nil {
		return fmt.Errorf("query legacy gotchas: %w", err)
	}
	var gotchas []legacyGotchaRow
	for rows.Next() {
		var r legacyGotchaRow
		if err := rows.Scan(&r.query, &r.score, &r.payload, &r.updatedAt); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan legacy gotcha: %w", err)
		}
		gotchas = append(gotchas, r)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate legacy gotchas: %w", err)
	}
	if err := rows.Close(); err != nil {
		return err
	}

	var communityTopicID string
	if len(gotchas) > 0 {
		communityTopicID, err = ensureKnowledgeTopicTx(ctx, tx, "community", "Community", "community")
		if err != nil {
			return err
		}
	}

	for _, r := range gotchas {
		if strings.TrimSpace(r.query) == "" {
			return fmt.Errorf("migrate legacy gotcha: empty query")
		}
		var meta struct {
			Title     string `json:"title"`
			SourceURL string `json:"source_url"`
		}
		if err := json.Unmarshal([]byte(r.payload), &meta); err != nil {
			return fmt.Errorf("migrate legacy gotcha %q: invalid json payload: %w", r.query, err)
		}
		title := strings.TrimSpace(meta.Title)
		if title == "" {
			title = r.query
		}
		sourceURL := strings.TrimSpace(meta.SourceURL)
		if sourceURL == "" {
			sourceURL = "https://community.local"
		}
		ts := r.updatedAt
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		const upsert = `
INSERT INTO knowledge_items (id, topic_id, kind, title, source_url, payload, score, created_at, updated_at)
VALUES (?, ?, 'gotcha', ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO NOTHING;`
		if _, err := tx.ExecContext(ctx, upsert, "gotcha:"+r.query, communityTopicID, title, sourceURL, r.payload, r.score, ts, ts); err != nil {
			return fmt.Errorf("migrate legacy gotcha %q: %w", r.query, err)
		}
	}

	if _, err := tx.ExecContext(ctx, "DROP TABLE knowledge_community_gotchas;"); err != nil {
		return fmt.Errorf("drop legacy gotchas table: %w", err)
	}
	return nil
}

func ensureKnowledgeTopicTx(ctx context.Context, tx *sql.Tx, slug, name, category string) (string, error) {
	const insertTopic = `
INSERT OR IGNORE INTO knowledge_topics (id, name, slug, category, description, created_at)
VALUES (?, ?, ?, ?, '', ?);`
	if _, err := tx.ExecContext(ctx, insertTopic, "topic-"+slug, name, slug, category, time.Now().UTC()); err != nil {
		return "", fmt.Errorf("ensure knowledge topic %q: %w", slug, err)
	}
	var id string
	if err := tx.QueryRowContext(ctx, "SELECT id FROM knowledge_topics WHERE slug = ? LIMIT 1;", slug).Scan(&id); err != nil {
		return "", fmt.Errorf("lookup knowledge topic %q: %w", slug, err)
	}
	return id, nil
}

func normalizeKnowledgeSlug(raw string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "general"
	}
	return slug
}

// Maintain runs the maintenance of a writable file database: PRAGMA optimize
// refreshes only the statistics the queries actually run need, and
// wal_checkpoint(TRUNCATE) folds the WAL back so the database is left as one
// file. It is idempotent and cheap enough to run on close; a read-only or
// in-memory database does nothing. A checkpoint that cannot finish because
// another connection is using the file is reported, never retried in a loop.
func (db *DB) Maintain(ctx context.Context) error {
	if db == nil || db.DB == nil || db.readOnly || db.path == "" || db.path == ":memory:" {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, err := db.ExecContext(ctx, "PRAGMA optimize;"); err != nil {
		return fmt.Errorf("sqlite: optimize %s: %w", db.path, err)
	}
	var busy, logFrames, checkpointed int
	if err := db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE);").Scan(&busy, &logFrames, &checkpointed); err != nil {
		return fmt.Errorf("sqlite: checkpoint %s: %w", db.path, err)
	}
	if busy != 0 {
		return fmt.Errorf("sqlite: checkpoint of %s left %d WAL frames: another connection is using it", db.path, logFrames-checkpointed)
	}
	return nil
}

// Close maintains a writable file database best-effort and closes the
// underlying sql.DB idempotently. A maintenance failure never blocks the
// close: it is reported on stderr and only the close error is returned.
func (db *DB) Close() error {
	if db == nil || db.DB == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.Maintain(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "warning: %v\n", err)
	}
	return db.DB.Close()
}

// WithTx runs a function inside a database transaction with write lock synchronization.
func (db *DB) WithTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	db.writeMu.Lock()
	defer db.writeMu.Unlock()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
