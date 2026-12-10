# ADR 0023: Segregated Database Schemas for Workspace vs Global Knowledge

- **Status:** Proposed
- **Date:** 2026-11-07
- **Supersedes / Amends:** ADR 0022 (SQLite schema refinement)

## Context

During the migration from `bbolt` to pure-Go SQLite (`modernc.org/sqlite`, ADR 0022), a monolithic DDL migration (`schemaMigrationDDL` in `internal/shared/platform/sqlite/engine.go`) was introduced. This DDL indiscriminately creates 13 tables across every SQLite instance initialized by Pandorx.

In practice, Pandorx operates two distinct embedded database scopes with completely orthogonal lifecycles and retention rules:
1. **Workspace Database (`~/.pandorx/projects/<project>/pandorx.db`):**
   - Scoped strictly to an individual repository workspace.
   - Holds orchestration workflows, lineage hash chains, flow receipts, worker queue tasks (`delegation_jobs`), project decisions, and interactive chat sessions.
2. **Global Knowledge Database (`~/.pandorx/knowledge/pandorx.db`):**
   - Scoped globally across all projects on the host system.
   - Holds technological documentation, community gotchas, architectural patterns, and cross-project knowledge with mandatory provenance (`source_url`).

Operational inspection revealed that:
- The workspace database maintains 0 rows across knowledge tables.
- The global knowledge database maintains 0 rows across lineage, chat, and delegation tables.
- Within knowledge persistence, three disparate models coexist redundantly: flat library docs (`knowledge_tech_docs`), flat community search entries (`knowledge_community_gotchas`), and hierarchical topic/subtopic tables (`knowledge_topics`, `knowledge_subtopics`).
- Unused dead tables (`project_state`, `project_work_log`) have accumulated 0 rows, as work progress is authoritatively captured by PDD markdown artifacts (`pdd/active/`) and execution lineages.

## Decision

Segregate Pandorx SQLite persistence into two distinct, purpose-driven schemas and unify the knowledge model.

### 1. Distinct Schema Domains

The SQLite engine will support scoped schema initializations:

#### A. Workspace Schema (`ScopeProject`)
Contains exclusively workspace-bound entities:
- `lineages`: flow execution metadata and state.
- `step_records`: cryptographic step execution chain (`FOREIGN KEY -> lineages(id)`).
- `receipts`: sealed review receipts. At the time of this decision, they used
  `gentle-ai.review-receipt/v1`; new receipts use the Pandorx-owned
  `pandorx.review-receipt/v1` contract, while historical rows remain readable.
- `delegation_jobs`: worker queue for multi-agent task dispatching.
- `project_decisions`: architectural decisions and constraints recorded in the project.
- `chat_sessions` & `chat_messages`: interactive TUI/CLI conversation history.

Dead tables (`project_state`, `project_work_log`) are eliminated.

#### B. Global Knowledge Schema (`ScopeKnowledge`)
Contains exclusively cross-project knowledge entities:
- `knowledge_topics`: categories, frameworks, and technologies (e.g., `golang`, `sqlite`, `react`).
  - Columns: `id` (UUID), `name`, `slug` (UNIQUE), `category`, `description`, `created_at`.
- `knowledge_items`: unified repository replacing `knowledge_tech_docs` and `knowledge_community_gotchas`.
  - Columns:
    - `id TEXT PRIMARY KEY`
    - `topic_id TEXT NOT NULL` (`FOREIGN KEY REFERENCES knowledge_topics(id) ON DELETE CASCADE`)
    - `kind TEXT NOT NULL` (`doc`, `gotcha`, `pattern`, `adr`)
    - `title TEXT NOT NULL`
    - `source_url TEXT NOT NULL` (mandatory provenance)
    - `payload TEXT NOT NULL` (structured JSON payload)
    - `score INTEGER NOT NULL DEFAULT 0`
    - `created_at TIMESTAMP NOT NULL`
    - `updated_at TIMESTAMP NOT NULL`
  - Indexes: `idx_knowledge_items_topic`, `idx_knowledge_items_kind`, `idx_knowledge_items_source`.

### 2. Engine API Update

`internal/shared/platform/sqlite/engine.go` will accept a target `Scope` on initialization:

```go
type DatabaseScope string

const (
    ScopeWorkspace DatabaseScope = "workspace"
    ScopeKnowledge DatabaseScope = "knowledge"
)

type Config struct {
    Path        string
    Scope       DatabaseScope
    BusyTimeout int
}
```

Migrations will execute only the DDL relevant to the designated `Scope`.

### 3. Migration and Backward Compatibility

1. **Workspace Migration:**
   - Drop orphaned knowledge tables (`knowledge_*`) from existing workspace databases.
   - Deprecate `project_state` and `project_work_log`.
2. **Knowledge Migration:**
   - Drop orphaned workspace tables (`lineages`, `step_records`, `receipts`, `delegation_jobs`, `chat_*`, `project_*`) from global knowledge databases.
   - Consolidate legacy `knowledge_tech_docs` and `knowledge_community_gotchas` rows into `knowledge_items` via an automated migration script.

## Consequences

### Positive
- Eliminates table clutter and cognitive overhead when inspecting database state.
- Prevents accidental storage of project-specific decisions into the global knowledge database.
- Unifies knowledge indexing and search queries under a clean topic-item relational structure.
- Reduces database overhead and WAL synchronization cost.

### Negative / Tradeoffs
- Requires updating SQLite adapter tests to initialize with the appropriate `Scope`.
- Requires a one-time migration for existing host databases.
