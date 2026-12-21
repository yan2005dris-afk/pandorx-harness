package sqlite

// workspaceSchemaDDL contains the DDL for the Workspace SQLite database.
// Tables: lineages, step_records, receipts, delegation_jobs, delegation_attempts, project_decisions,
// project_inspection, chat_sessions, chat_messages, execution_runs. Dead tables
// (project_state, project_work_log) are excluded.
var workspaceSchemaDDL = `
CREATE TABLE IF NOT EXISTS lineages (
    id TEXT PRIMARY KEY,
    flow_name TEXT NOT NULL,
    task TEXT NOT NULL,
    state TEXT NOT NULL,
    status TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    completed_at TIMESTAMP,
    payload TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS step_records (
    step_id TEXT PRIMARY KEY,
    lineage_id TEXT NOT NULL,
    sequence INTEGER NOT NULL,
    kind TEXT NOT NULL,
    lens TEXT,
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    identity TEXT NOT NULL,
    started_at TIMESTAMP NOT NULL,
    sealed_at TIMESTAMP NOT NULL,
    payload TEXT NOT NULL,
    FOREIGN KEY(lineage_id) REFERENCES lineages(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_step_records_lineage ON step_records(lineage_id, sequence);

CREATE TABLE IF NOT EXISTS receipts (
    lineage_id TEXT PRIMARY KEY,
    schema TEXT NOT NULL,
    terminal_state TEXT NOT NULL,
    risk_level TEXT,
    payload TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL
);

CREATE TABLE IF NOT EXISTS capabilities (
    kind TEXT NOT NULL,
    id TEXT NOT NULL,
    payload TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    PRIMARY KEY (kind, id)
);

CREATE TABLE IF NOT EXISTS project_decisions (
    id TEXT PRIMARY KEY,
    category TEXT NOT NULL,
    stage TEXT,
    title TEXT NOT NULL,
    payload TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_project_decisions_stage ON project_decisions(stage);
CREATE INDEX IF NOT EXISTS idx_project_decisions_category ON project_decisions(category);

CREATE TABLE IF NOT EXISTS project_inspection (
    id TEXT PRIMARY KEY,
    root TEXT NOT NULL,
    payload TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

CREATE VIRTUAL TABLE IF NOT EXISTS project_decisions_fts USING fts5(
    id UNINDEXED,
    title,
    content
);

CREATE TRIGGER IF NOT EXISTS trg_project_decisions_ai AFTER INSERT ON project_decisions BEGIN
    DELETE FROM project_decisions_fts WHERE id = NEW.id;
    INSERT INTO project_decisions_fts(id, title, content)
    VALUES (NEW.id, NEW.title, CASE WHEN json_valid(NEW.payload) THEN coalesce(json_extract(NEW.payload, '$.content'), '') ELSE '' END);
END;

CREATE TRIGGER IF NOT EXISTS trg_project_decisions_au AFTER UPDATE ON project_decisions BEGIN
    DELETE FROM project_decisions_fts WHERE id = OLD.id;
    INSERT INTO project_decisions_fts(id, title, content)
    VALUES (NEW.id, NEW.title, CASE WHEN json_valid(NEW.payload) THEN coalesce(json_extract(NEW.payload, '$.content'), '') ELSE '' END);
END;

CREATE TRIGGER IF NOT EXISTS trg_project_decisions_ad AFTER DELETE ON project_decisions BEGIN
    DELETE FROM project_decisions_fts WHERE id = OLD.id;
END;

CREATE TABLE IF NOT EXISTS project_record_index (
    kind TEXT NOT NULL,
    id TEXT NOT NULL,
    title TEXT NOT NULL,
    path TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMP NOT NULL,
    PRIMARY KEY (kind, id)
);

CREATE INDEX IF NOT EXISTS idx_project_record_index_path ON project_record_index(path);

CREATE TABLE IF NOT EXISTS project_relations (
    source_kind TEXT NOT NULL,
    source_id TEXT NOT NULL,
    relation_type TEXT NOT NULL,
    target_scope TEXT NOT NULL CHECK (target_scope IN ('project', 'knowledge', 'external')),
    target_kind TEXT NOT NULL,
    target_id TEXT NOT NULL,
    provenance TEXT NOT NULL CHECK (provenance IN ('user', 'agent')),
    evidence TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    PRIMARY KEY (source_kind, source_id, relation_type, target_scope, target_kind, target_id)
);

CREATE INDEX IF NOT EXISTS idx_project_relations_source ON project_relations(source_kind, source_id);
CREATE INDEX IF NOT EXISTS idx_project_relations_target ON project_relations(target_scope, target_kind, target_id);

CREATE TABLE IF NOT EXISTS project_work_log (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    id TEXT NOT NULL UNIQUE,
    kind TEXT NOT NULL,
    status TEXT NOT NULL,
    payload TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_project_work_log_kind_seq ON project_work_log(kind, seq DESC);

CREATE TABLE IF NOT EXISTS project_state (
    id TEXT PRIMARY KEY,
    payload TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

CREATE TABLE IF NOT EXISTS delegation_jobs (
    id TEXT PRIMARY KEY,
    seq INTEGER NOT NULL,
    role TEXT NOT NULL,
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    task TEXT NOT NULL,
    phase TEXT NOT NULL DEFAULT '',
    ticket_id TEXT,
    group_id TEXT,
    base_branch TEXT,
    resume INTEGER NOT NULL DEFAULT 0,
    skills TEXT NOT NULL DEFAULT '[]',
    required_capabilities TEXT NOT NULL DEFAULT '[]',
    idempotency_key TEXT,
    request_hash TEXT,
    max_attempts INTEGER NOT NULL DEFAULT 1,
    retry_count INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMP,
    last_error_code TEXT,
    cancel_reason TEXT,
    priority INTEGER NOT NULL DEFAULT 0,
    state TEXT NOT NULL DEFAULT 'queued',
    question TEXT,
    user_answer TEXT,
    require_review_approval INTEGER,
    result_code TEXT,
    question_details TEXT,
    lineage_id TEXT,
    step_id TEXT,
    output TEXT,
    error TEXT,
    created_at TIMESTAMP NOT NULL,
    claimed_by TEXT,
    lease_expires_at TIMESTAMP,
    lease_generation INTEGER NOT NULL DEFAULT 0,
    queued_at TIMESTAMP,
    started_at TIMESTAMP,
    heartbeat_at TIMESTAMP,
    finished_at TIMESTAMP,
    budget_lines INTEGER NOT NULL DEFAULT 0,
    execution_timeout_ms INTEGER NOT NULL DEFAULT 0,
    max_tokens INTEGER NOT NULL DEFAULT 0,
    max_cost_usd REAL NOT NULL DEFAULT 0,
    max_turns INTEGER NOT NULL DEFAULT 0,
    checkpoint_id TEXT,
    answer_command_id TEXT,
    answered_by TEXT,
    answered_at TIMESTAMP,
    human_answer_pending INTEGER NOT NULL DEFAULT 0
);

DROP INDEX IF EXISTS idx_delegation_jobs_state_seq;
CREATE INDEX IF NOT EXISTS idx_delegation_jobs_state_priority_seq ON delegation_jobs(state, priority DESC, seq ASC);
CREATE INDEX IF NOT EXISTS idx_delegation_jobs_state_provider_model ON delegation_jobs(state, provider, model);
CREATE UNIQUE INDEX IF NOT EXISTS idx_delegation_jobs_idempotency_unique ON delegation_jobs(idempotency_key) WHERE idempotency_key IS NOT NULL AND idempotency_key <> '';
DROP INDEX IF EXISTS idx_delegation_jobs_idempotency;
CREATE INDEX IF NOT EXISTS idx_delegation_jobs_request_hash ON delegation_jobs(request_hash) WHERE request_hash IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_delegation_jobs_group_seq ON delegation_jobs(group_id, seq ASC) WHERE group_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS delegation_attempts (
    id TEXT PRIMARY KEY,
    job_id TEXT NOT NULL,
    attempt_number INTEGER NOT NULL CHECK (attempt_number >= 0),
    lease_generation INTEGER NOT NULL,
    claimed_by TEXT NOT NULL,
    claimed_at TIMESTAMP NOT NULL,
    provider TEXT,
    model TEXT,
    state TEXT NOT NULL CHECK (state IN ('legacy_unknown', 'claimed', 'running', 'paused', 'succeeded', 'failed', 'cancelled', 'expired', 'skipped', 'lease_lost')),
    started_at TIMESTAMP,
    finished_at TIMESTAMP,
    result_code TEXT,
    error_code TEXT,
    lineage_id TEXT,
    step_id TEXT,
    UNIQUE (job_id, lease_generation),
    FOREIGN KEY (job_id) REFERENCES delegation_jobs(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS delegation_child_decisions (
    batch_id TEXT PRIMARY KEY,
    parent_job_id TEXT NOT NULL,
    parent_step_id TEXT NOT NULL,
    decision TEXT NOT NULL CHECK (decision IN ('approve', 'reject')),
    decided_at TIMESTAMP NOT NULL,
    mode TEXT NOT NULL DEFAULT 'pandorx' CHECK (mode IN ('pandorx', 'native')),
    results_json TEXT,
    UNIQUE (parent_job_id, parent_step_id)
);

CREATE TABLE IF NOT EXISTS delegation_job_groups (
    id TEXT PRIMARY KEY,
    authorize_pr_review INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL
);

CREATE TABLE IF NOT EXISTS delegation_group_events (
    cursor INTEGER PRIMARY KEY AUTOINCREMENT,
    group_id TEXT,
    kind TEXT NOT NULL,
    job_id TEXT,
    ticket_id TEXT,
    from_state TEXT,
    state TEXT,
    lineage_id TEXT,
    actor TEXT,
    cause_code TEXT,
    lease_generation INTEGER,
    repository TEXT,
    pr_number INTEGER,
    pr_sha TEXT,
    pr_url TEXT,
    detail TEXT,
    created_at TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_delegation_group_events_group_cursor ON delegation_group_events(group_id, cursor);
CREATE INDEX IF NOT EXISTS idx_delegation_group_events_job_cursor ON delegation_group_events(job_id, cursor);

CREATE TABLE IF NOT EXISTS delegation_provider_cooldowns (
    scope TEXT PRIMARY KEY,
    until TIMESTAMP NOT NULL,
    reason_code TEXT,
    source TEXT,
    job_id TEXT,
    updated_at TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_delegation_provider_cooldowns_until ON delegation_provider_cooldowns(until);

CREATE TABLE IF NOT EXISTS delegation_group_pr_events (
    repository TEXT NOT NULL,
    pr_number INTEGER NOT NULL,
    sha TEXT NOT NULL,
    group_id TEXT NOT NULL,
    url TEXT,
    created_at TIMESTAMP NOT NULL,
    PRIMARY KEY (repository, pr_number, sha)
);

CREATE TABLE IF NOT EXISTS native_fallback_attempts (
    id TEXT PRIMARY KEY,
    unit TEXT NOT NULL UNIQUE,
    session TEXT NOT NULL,
    runtime TEXT NOT NULL,
    cause TEXT NOT NULL,
    state TEXT NOT NULL,
    agent_id TEXT NOT NULL DEFAULT '',
    evidence TEXT NOT NULL DEFAULT '[]'
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_native_fallback_active_session
    ON native_fallback_attempts(session) WHERE state IN ('reserved', 'indeterminate');

CREATE TABLE IF NOT EXISTS chat_sessions (
    id TEXT PRIMARY KEY,
    payload TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

CREATE TABLE IF NOT EXISTS chat_messages (
    session_id TEXT NOT NULL,
    id TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    payload TEXT NOT NULL,
    -- Per-session insertion order assigned by the repository (ADR 0041 D4).
    -- NULL means a binary older than the sequence wrote the row; readers fall
    -- back to (created_at, id) for it. Appended last so a fresh table and an
    -- ALTER TABLE migration have the same column order.
    seq INTEGER,
    PRIMARY KEY (session_id, id)
);

CREATE INDEX IF NOT EXISTS idx_chat_messages_session ON chat_messages(session_id, created_at);
-- idx_chat_messages_session_seq is created by migrateChatMessageSequenceTx:
-- a v19 chat_messages table has no seq column yet when this DDL runs.

CREATE TABLE IF NOT EXISTS workspace_symbols (
    file_path TEXT NOT NULL,
    symbol_name TEXT NOT NULL,
    kind TEXT NOT NULL,
    receiver TEXT NOT NULL DEFAULT '',
    signature TEXT NOT NULL,
    start_line INTEGER NOT NULL,
    end_line INTEGER NOT NULL,
    file_sha256 TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    PRIMARY KEY (file_path, kind, receiver, symbol_name, start_line)
);

CREATE INDEX IF NOT EXISTS idx_workspace_symbols_file ON workspace_symbols(file_path, file_sha256);

CREATE TABLE IF NOT EXISTS agent_spans (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    trace_id TEXT NOT NULL,
    span_id TEXT NOT NULL UNIQUE,
    parent_span_id TEXT NOT NULL DEFAULT '',
    span_kind TEXT NOT NULL,
    name TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'UNSET',
    summary TEXT NOT NULL DEFAULT '',
    input_text TEXT NOT NULL DEFAULT '',
    output_text TEXT NOT NULL DEFAULT '',
    input_hash TEXT NOT NULL DEFAULT '',
    output_hash TEXT NOT NULL DEFAULT '',
    truncated INTEGER NOT NULL DEFAULT 0,
    attributes_json TEXT NOT NULL DEFAULT '{}',
    started_at TIMESTAMP NOT NULL,
    ended_at TIMESTAMP,
    duration_ms INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_agent_spans_trace ON agent_spans(trace_id, seq);
CREATE INDEX IF NOT EXISTS idx_agent_spans_parent ON agent_spans(parent_span_id);

CREATE TABLE IF NOT EXISTS tasks (
    id TEXT PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE,
    title TEXT NOT NULL,
    plan_markdown TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'plan',
    chat_session_id TEXT NOT NULL DEFAULT '',
    lineage_id TEXT NOT NULL DEFAULT '',
    review_verdict TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    -- Appended last so a fresh table and an ALTER TABLE migration have the
    -- same column order; every reader uses an explicit column list anyway.
    revision INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_tasks_status ON tasks(status, updated_at DESC);

CREATE TABLE IF NOT EXISTS subtasks (
    id TEXT PRIMARY KEY,
    task_id TEXT NOT NULL,
    seq INTEGER NOT NULL,
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    role TEXT NOT NULL DEFAULT 'implementer',
    status TEXT NOT NULL DEFAULT 'pending',
    job_id TEXT NOT NULL DEFAULT '',
    step_id TEXT NOT NULL DEFAULT '',
    evidence TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    FOREIGN KEY(task_id) REFERENCES tasks(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_subtasks_task ON subtasks(task_id, seq);
-- The UNIQUE(task_id, seq) index is created by migrateTaskRevisionTx so an
-- existing workspace with duplicate rows fails with an actionable error
-- instead of a raw DDL constraint error.

CREATE TABLE IF NOT EXISTS refinement_approvals (
    id TEXT PRIMARY KEY,
    lineage_id TEXT NOT NULL,
    proposal_kind TEXT NOT NULL CHECK (proposal_kind IN ('plan', 'review')),
    proposal_revision INTEGER NOT NULL CHECK (proposal_revision > 0),
    task_slug TEXT NOT NULL DEFAULT '',
    decision TEXT NOT NULL CHECK (decision IN ('approve', 'reject', 'request_changes')),
    feedback TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'applied')),
    task_revision INTEGER NOT NULL DEFAULT 0 CHECK (task_revision >= 0),
    created_at TIMESTAMP NOT NULL,
    applied_at TIMESTAMP,
    CHECK ((state = 'pending' AND applied_at IS NULL) OR (state = 'applied' AND applied_at IS NOT NULL)),
    UNIQUE (idempotency_key),
    UNIQUE (lineage_id, proposal_kind, proposal_revision)
);

CREATE INDEX IF NOT EXISTS idx_refinement_approvals_task ON refinement_approvals(task_slug, created_at DESC);

-- execution_runs is the authorized execution of a frozen task revision
-- (ADR 0040). It references Job, Attempt, Lineage and Step instead of fixing a
-- cardinality. payload reserves additive data (for example the resolved
-- configuration) without further DDL; readers use the columns below.
CREATE TABLE IF NOT EXISTS execution_runs (
    id TEXT PRIMARY KEY,
    task_slug TEXT NOT NULL,
    task_representation TEXT NOT NULL CHECK (task_representation IN ('markdown', 'sqlite')),
    task_revision INTEGER NOT NULL CHECK (task_revision >= 0),
    task_status TEXT NOT NULL DEFAULT '',
    plan_hash TEXT NOT NULL,
    authorization_basis TEXT NOT NULL CHECK (authorization_basis IN ('approval', 'legacy_task_status')),
    approval_id TEXT NOT NULL DEFAULT '',
    authorization_scope TEXT NOT NULL DEFAULT '',
    authorization_source TEXT NOT NULL DEFAULT '',
    authorization_reason TEXT NOT NULL DEFAULT '',
    job_id TEXT NOT NULL DEFAULT '',
    attempt_id TEXT NOT NULL DEFAULT '',
    lineage_id TEXT NOT NULL DEFAULT '',
    step_id TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    state TEXT NOT NULL,
    generation INTEGER NOT NULL DEFAULT 0 CHECK (generation >= 0),
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    payload TEXT NOT NULL DEFAULT '{}'
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_execution_runs_idempotency ON execution_runs(idempotency_key);
CREATE UNIQUE INDEX IF NOT EXISTS idx_execution_runs_approval ON execution_runs(approval_id) WHERE approval_id IS NOT NULL AND approval_id <> '';
CREATE INDEX IF NOT EXISTS idx_execution_runs_task ON execution_runs(task_slug, task_revision);
CREATE INDEX IF NOT EXISTS idx_execution_runs_job ON execution_runs(job_id);
CREATE INDEX IF NOT EXISTS idx_execution_runs_state ON execution_runs(state, created_at);

`
