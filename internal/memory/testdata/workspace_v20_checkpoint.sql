-- v20 workspace checkpoint fixture for the A38 WU3 compatibility test (ADR 0042).
--
-- It is the pre-answer shape, not the current schema with columns dropped:
-- delegation_jobs has no checkpoint_id, answer_command_id, answered_by or
-- answered_at, schema_migrations records v20, and the rows are the ones a v20
-- build wrote: an answered Job (user_answer kept), a paused Job with a typed
-- question and a finished Job that fixes the order. Opening it with the current
-- binary creates the rest of the schema and runs the v20 -> v21 migration.

CREATE TABLE schema_migrations (scope TEXT PRIMARY KEY, version INTEGER NOT NULL);
INSERT INTO schema_migrations (scope, version) VALUES ('workspace', 20);

CREATE TABLE delegation_jobs (
    id TEXT PRIMARY KEY, seq INTEGER NOT NULL, role TEXT NOT NULL,
    provider TEXT NOT NULL, model TEXT NOT NULL, task TEXT NOT NULL,
    phase TEXT NOT NULL DEFAULT '', ticket_id TEXT, group_id TEXT, base_branch TEXT,
    resume INTEGER NOT NULL DEFAULT 0, skills TEXT NOT NULL DEFAULT '[]',
    required_capabilities TEXT NOT NULL DEFAULT '[]', idempotency_key TEXT, request_hash TEXT,
    max_attempts INTEGER NOT NULL DEFAULT 1, retry_count INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMP, last_error_code TEXT, cancel_reason TEXT,
    priority INTEGER NOT NULL DEFAULT 0, state TEXT NOT NULL DEFAULT 'queued',
    question TEXT, user_answer TEXT, require_review_approval INTEGER, result_code TEXT,
    question_details TEXT, lineage_id TEXT, step_id TEXT, output TEXT, error TEXT,
    created_at TIMESTAMP NOT NULL, claimed_by TEXT, lease_expires_at TIMESTAMP,
    lease_generation INTEGER NOT NULL DEFAULT 0, queued_at TIMESTAMP, started_at TIMESTAMP,
    heartbeat_at TIMESTAMP, finished_at TIMESTAMP, budget_lines INTEGER NOT NULL DEFAULT 0,
    execution_timeout_ms INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_delegation_jobs_state_priority_seq ON delegation_jobs(state, priority DESC, seq ASC);

CREATE TABLE delegation_group_events (
    cursor INTEGER PRIMARY KEY AUTOINCREMENT, group_id TEXT, kind TEXT NOT NULL,
    job_id TEXT, ticket_id TEXT, from_state TEXT, state TEXT, lineage_id TEXT,
    actor TEXT, cause_code TEXT, lease_generation INTEGER, repository TEXT,
    pr_number INTEGER, pr_sha TEXT, pr_url TEXT, detail TEXT, created_at TIMESTAMP NOT NULL
);
CREATE INDEX idx_delegation_group_events_job_cursor ON delegation_group_events(job_id, cursor);

INSERT INTO delegation_jobs
    (id, seq, role, provider, model, task, state, question, question_details, user_answer, lineage_id, step_id, created_at, queued_at)
VALUES
    ('job-answered', 1, 'implementer', 'mock', 'test', 'answered work', 'queued',
     'Which storage?', '{"question":"Which storage?","options":[{"label":"SQLite"},{"label":"Postgres","recommended":true}]}',
     '["SQLite"]', 'lin-1', 'step-1', '2026-01-02T00:00:00Z', '2026-01-02T00:10:00Z'),
    ('job-paused', 2, 'implementer', 'mock', 'test', 'paused work', 'needs_input',
     'Which queue?', '{"question":"Which queue?","options":[{"label":"SQS"},{"label":"Kafka"}]}',
     NULL, 'lin-2', 'step-2', '2026-01-02T00:00:00Z', NULL),
    ('job-done', 3, 'implementer', 'mock', 'test', 'finished work', 'done',
     NULL, NULL, NULL, 'lin-3', 'step-3', '2026-01-02T00:00:00Z', '2026-01-02T00:05:00Z');

INSERT INTO delegation_group_events (group_id, kind, job_id, from_state, state, actor, cause_code, created_at)
VALUES
    (NULL, 'job_state', 'job-answered', 'needs_input', 'queued', 'human', 'human_answer', '2026-01-02T00:10:00Z'),
    (NULL, 'job_state', 'job-paused', 'running', 'needs_input', 'worker', 'needs_input', '2026-01-02T00:20:00Z');
