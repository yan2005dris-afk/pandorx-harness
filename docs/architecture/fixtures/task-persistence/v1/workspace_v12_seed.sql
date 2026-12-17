-- Workspace v12 board seed for the A34.1 fixture: pre-revision board shape
-- (no tasks.revision) with schema_migrations at 12. Opening it with a binary
-- that carries the v13 migration creates the remaining tables and adds
-- tasks.revision DEFAULT 0.
--   task-dual-store-item       S1/S7/S8: same slug as pdd/progress/dual-store-item.md
--   task-sqlite-only-item      S2: board-only row, no document
--   task-divergent-status-item S4: mirror says plan, document says progress

CREATE TABLE IF NOT EXISTS schema_migrations (
    scope TEXT PRIMARY KEY,
    version INTEGER NOT NULL
);
INSERT INTO schema_migrations (scope, version) VALUES ('workspace', 12)
ON CONFLICT(scope) DO UPDATE SET version = 12;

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
    updated_at TIMESTAMP NOT NULL
);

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

INSERT INTO tasks (id, slug, title, plan_markdown, status, chat_session_id, lineage_id, review_verdict, created_at, updated_at)
VALUES
    ('task-dual-store-item', 'dual-store-item', 'Dual store item',
     '# Plan: Dual store item

Status: progress

## 1. Descripción y alcance

Cuerpo del espejo, más corto que el documento vivo: el export lo usaría para
sobrescribir el documento si no se aplica la regla de autoridad.',
     'progress', '', '', '', '2026-12-17 00:00:00', '2026-12-17 00:00:00'),
    ('task-sqlite-only-item', 'sqlite-only-item', 'SQLite only item',
     '# Plan: SQLite only item

Status: plan',
     'plan', '', '', '', '2026-12-17 00:00:00', '2026-12-17 00:00:00'),
    ('task-divergent-status-item', 'divergent-status-item', 'Divergent status item',
     '# Plan: Divergent status item

Status: progress',
     'plan', '', '', '', '2026-12-17 00:00:00', '2026-12-17 00:00:00');

INSERT INTO subtasks (id, task_id, seq, title, description, role, status, job_id, step_id, evidence, created_at, updated_at)
VALUES
    ('task-dual-store-item-sub-1', 'task-dual-store-item', 1, 'Implementar el caso de uso', '', 'implementer', 'in_progress', 'job-demo-1', 's_demo_1', 'attempt 1', '2026-12-17 00:00:00', '2026-12-17 00:00:00'),
    ('task-dual-store-item-sub-3', 'task-dual-store-item', 3, 'Fila que el checklist ya no declara', '', 'implementer', 'in_progress', 'job-demo-3', '', '', '2026-12-17 00:00:00', '2026-12-17 00:00:00');
