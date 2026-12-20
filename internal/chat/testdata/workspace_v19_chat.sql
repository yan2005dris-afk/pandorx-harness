-- v19 workspace chat fixture for the A37 WU4 compatibility test (ADR 0041 D6).
--
-- It is the pre-sequence shape, not the current schema with a column dropped:
-- chat_messages has no seq column or its index, schema_migrations records
-- workspace v19, and the rows are the ones a v19 build wrote:
--   * one general-thread session (payload v1) with a provider handle;
--   * three messages: v1, v2 with task identity, and one without schema;
--   * one task whose chat_session_id/lineage_id point at that thread and lineage.
-- Opening this database with the current binary creates the rest of the
-- workspace schema and runs the v19 -> v20 chat migration over it.

CREATE TABLE schema_migrations (
    scope TEXT PRIMARY KEY,
    version INTEGER NOT NULL
);
INSERT INTO schema_migrations (scope, version) VALUES ('workspace', 19);

CREATE TABLE chat_sessions (
    id TEXT PRIMARY KEY,
    payload TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

CREATE TABLE chat_messages (
    session_id TEXT NOT NULL,
    id TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    payload TEXT NOT NULL,
    PRIMARY KEY (session_id, id)
);
CREATE INDEX idx_chat_messages_session ON chat_messages(session_id, created_at);

CREATE TABLE tasks (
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
    revision INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_tasks_status ON tasks(status, updated_at DESC);

INSERT INTO chat_sessions (id, payload, updated_at) VALUES (
    'cs_legacy',
    '{"schema":"pandorx.chat/v1","id":"cs_legacy","workspace_dir":"/tmp/a37-workspace","provider_session_id":"prov-legacy","updated_at":"2026-01-02T04:00:00Z","message_count":3}',
    '2026-01-02T04:00:00Z'
);

INSERT INTO chat_messages (session_id, id, created_at, payload) VALUES
    ('cs_legacy', 'cm_v1', '2026-01-02T01:00:00Z',
     '{"schema":"pandorx.chat/v1","id":"cm_v1","session_id":"cs_legacy","role":"user","content":"first turn","created_at":"2026-01-02T01:00:00Z"}'),
    ('cs_legacy', 'cm_v2', '2026-01-02T02:00:00Z',
     '{"schema":"pandorx.chat/v2","id":"cm_v2","session_id":"cs_legacy","role":"assistant","content":"second turn","task_id":"a37-task","lineage_id":"lin-a37","created_at":"2026-01-02T02:00:00Z"}'),
    ('cs_legacy', 'cm_unversioned', '2026-01-02T03:00:00Z',
     '{"id":"cm_unversioned","session_id":"cs_legacy","role":"user","content":"legacy turn","created_at":"2026-01-02T03:00:00Z"}');

INSERT INTO tasks (id, slug, title, chat_session_id, lineage_id, created_at, updated_at) VALUES (
    'task-a37', 'a37-task', 'A37 task', 'cs_legacy', 'lin-a37',
    '2026-01-02T00:00:00Z', '2026-01-02T04:00:00Z'
);
