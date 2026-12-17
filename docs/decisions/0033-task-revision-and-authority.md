# ADR 0033: Task Revision and Authority Between Markdown and the SQLite Mirror

- **Status:** Accepted
- **Date:** 2026-12-17
- **Deciders:** Pandorx project owner
- **Work item:** `task-identity-audit-a33` (A33.2, epic #67)
- **Related:** [A33 audit](../architecture/task-identity-a33.md), ADR 0030 (canonical PDD columns), A34 (#68), A36 (#70), A46 (#80)
- **Extends:** ADR 0030 with the revision and authority rules between the living document and the SQLite board.

## Context

The A33.1 audit ([`docs/architecture/task-identity-a33.md`](../architecture/task-identity-a33.md), inventory in [`pdd/progress/task-identity-audit-a33.md`](../../pdd/progress/task-identity-audit-a33.md)) found that the same PDD work item is represented at least four ways: the living document `pdd/<column>/<slug>.md`, the SQLite rows `tasks`/`subtasks`, the work-log entry, and execution records (job, attempt, lineage, step). It also found no concurrency control:

- `UpsertTask` and `UpsertSubtask` overwrite unconditionally (`internal/pdd/adapters/sqlite/board_store_sqlite.go`).
- `pandorx pdd move` rewrites `Status:` without detecting concurrent edits (`cmd/pandorx/pdd_cmd.go`).
- `import-pdd` and `export-pdd` can overwrite in both directions (`internal/pdd/app/board/board.go`).
- `resolveTicket` prefers SQLite over markdown, so a stale mirror can shadow a newer document (`internal/orchestration/app/delegate/service.go`).

The audit left seven questions open (§9.4 of the inventory). The project owner decided them. This record turns those decisions into a contract; it defines no implementation. A34.2 and A34.3 implement and test it under their own approved PDD. The work log is append-only and stays outside this contract.

## Decision

All mutations of a PDD task go through compare-and-swap (CAS) on a per-work-item revision. The markdown living document is authoritative for `Status`, and the SQLite board is a reconstructible mirror.

| Audit question | Decision |
|---|---|
| 1. Canonical identity: slug or opaque ID | D1: slug |
| 2. SQLite mirror or source of truth | D2: markdown owns `Status`; SQLite is a mirror |
| 3. Move `pandorx task` under `pandorx pdd` | D6: not now; separate CLI change |
| 4. Subtasks derived or manual | D7: derived from `## Tasks`, markdown → SQLite |
| 5. Fix discarded work-log entries in A34 | D8: yes |
| 6. A33.2 scope: board, markdown or both | D5: both, under the D2 authority rule |
| 7. Import `pdd/tasks` into the board | D9: no; ADR 0030 keeps it as the feature specification |

D3, D4 and D10 define the revision contract itself.

### D1. The slug is the canonical identity

For PDD-originated work the canonical external key is the slug. It is stable, human-readable, and already shared by `pdd/<column>/<slug>.md`, `pdd/tasks/<slug>.md`, the board (`task-<slug>`) and PDD work-log entries (ID = slug). `task-<slug>` is the board's representation of the same key, not a second identity, and `<taskID>-sub-<n>` is a child key scoped to it. Product-only work keeps its `wl_<hex>` ID.

An opaque ID with the slug as alias remains a possible later change. A34 must not introduce it without a new decision: it would touch every consumer, and the slug already crosses all representations. Joins by title (for example `pandorx status`) are a symptom of the missing key and must move to the slug or a typed reference, not establish another identity.

### D2. Markdown is authoritative for Status; SQLite is a derived mirror

- The living document in `pdd/{plan,progress,review,archive}/<slug>.md` is the source of truth for the work item's `Status`. The column directory and the canonical `Status:` value must agree (ADR 0030). If they disagree, readers treat the document as invalid and no mirror write happens.
- The `tasks` row is a cache or mirror. It is reconstructible with `import-pdd` and must never shadow an existing document. `resolveTicket` and every other reader that today prefers SQLite must prefer an existing markdown document and may fall back to SQLite only when no document exists.
- Board-only rows created by `pandorx task create` are not PDD living documents. The authority rule does not apply to them, and import reports them as outside the mirror instead of deleting them.
- `export-pdd` is a markdown write. It must preserve the document's authoritative `Status` and never copy the mirror's Status over it. If the mirror Status differs from the document, export fails with a conflict; the remedy is to import or to move the document.

### D3. Revision lives in each mutable representation

There is one revision per work-item aggregate (the task row plus its subtasks), not one per field or per subtask. The markdown document and the mirror row each hold their own counter; they are not required to be equal. The authority rule (D2), not the number, orders them.

**Markdown**

- `Revision: <n>` lives in the metadata region, parsed with the same region rules as `Status:`: a YAML frontmatter `revision:` or a header field before the first H2 heading. Canonical position: immediately after `Status:`.
- The value is a non-negative decimal integer within int64. Exactly one field is allowed; a duplicate or a non-numeric value invalidates the document, the same way multiple `Status:` fields are rejected today.
- Absent means 0. A document is never rewritten just to add the field; the first accepted write inserts `Revision: 1`.
- `pdd/tasks/*.md` feature specifications are not versioned by this contract.

**SQLite**

- `tasks.revision INTEGER NOT NULL DEFAULT 0`. There is no revision column on `subtasks`: subtask writes are guarded by the parent task's revision.
- Existing rows are 0; no backfill. `updated_at` stays informational and is never used as a CAS token.

**Increment**

- An accepted write that changes persisted state sets `revision = expected_revision + 1`. Exactly one step: no jumps, no reuse, no decrement.
- A write that changes nothing (an upsert with identical values) succeeds when the expectation matches and leaves the revision unchanged.
- A delete is CAS'd like any other write but does not increment: the record ceases to exist.
- A revision number identifies one persisted state and is never edited in place: any change produces a higher number. It is a concurrency token, not a history. Markdown history is Git; the mirror keeps no history because it is reconstructible. A revision-history table would be a separate decision.

### D4. Conflicts are typed, explicit and non-destructive

- The CAS check and the write happen in one critical section: one SQL statement or transaction for SQLite (`UPDATE ... WHERE revision = ?`, then check `RowsAffected`), and an exclusive lock plus re-read for markdown.
- On mismatch nothing is written. The operation returns a typed `RevisionConflictError` carrying `slug`, `representation` (`markdown` or `sqlite`), `expected_revision` and `actual_revision`. It wraps a sentinel `ErrRevisionConflict` for `errors.Is`.
- CLI: non-zero exit and the message `revision conflict for task "<slug>" (<representation>): expected <n>, current <m>; re-read and retry`. JSON output and MCP tools use the stable code `revision_conflict` with the same fields.
- No automatic retry, no merge and no `--force` in this contract. The caller re-reads and decides.

### D5. A33.2 covers both sides under the authority rule

The revision contract applies to the markdown document and to the SQLite mirror. The work log is append-only and stays out of it. This ADR is the A33.2 deliverable; A34.2 and A34.3 implement it.

### D6. CLI names remain for now

`pandorx task` stays as the board command and `pandorx pdd next` keeps its name. Moving the board under `pandorx pdd` (and renaming `pdd next`) is a separate CLI change with its own aliases and compatibility window. The name collision documented in the audit is acknowledged, not resolved here.

### D7. SQLite subtasks are derived from `## Tasks`

The direction is markdown → SQLite only. `import-pdd` parses the `## Tasks` checklist (`- [ ] T<n>: title`, grammar already shared by `pddsearch` and `pdd_index`) and reconciles `subtasks` by `(task_id, seq)`:

- Create missing rows by seq and update their titles.
- Preserve execution fields (status, role, evidence, job_id, step_id) of matching rows.
- Never invent rows that markdown does not declare.
- Rows removed from markdown are deleted only when they carry no execution state (status other than pending, or a non-empty job_id, step_id or evidence). Otherwise import reports them and requires an explicit prune.

`pandorx task subtask` becomes an execution-state update on a derived row; it cannot change its seq or title. The checkbox is plan structure and stays in markdown; it is not mapped onto execution status.

### D8. Discarded work-log entries are fixed in A34

`run_flow.recordWork` currently ignores validation errors, so `orchestrator_cost` entries and lineage states are dropped silently. A34 must stop dropping entries: either persist a valid entry or report the rejection. The work log keeps its append-only `pandorx.work_log_entry/v1` payload; any vocabulary extension is additive or a v2, never a reinterpretation of v1.

### D9. `pdd/tasks/*.md` stays out of the board

Confirmed by ADR 0030: `pdd/tasks/<slug>.md` is the feature specification, distinct from the living document, and the board imports only the four living columns. Search and relations keep indexing it. Its `Status: active` is not a board column status.

### D10. Cross-store operations

- **`import-pdd` (markdown → SQLite):** read the authoritative document, require column/Status agreement, and update each mirror row with CAS on the revision read inside the same transaction. Any conflict aborts the whole import; there is no partial mirror. Mirror rows without a document are reported, not deleted.
- **`export-pdd` (SQLite → markdown):** require the markdown expected revision, refuse to run when the document Status and the mirror Status differ, and write `Revision = expected + 1` while keeping the document Status. It updates the existing `Revision:` field instead of adding a second one.
- **`pandorx pdd move`:** writes markdown only (`git mv` plus `Status:` plus `Revision + 1`) and requires the expected revision. The mirror catches up by import.

## Compatibility and migration

- **Markdown:** documents without `Revision:` remain readable at revision 0; readers and `pdd doctor` tolerate the absence. The first tool write adds the field. Manual edits that do not update `Revision:` are not detected by CAS: the contract protects writes made through the tool, not arbitrary editors.
- **SQLite:** additive `ALTER TABLE tasks ADD COLUMN revision INTEGER NOT NULL DEFAULT 0` at the next workspace schema version (currently v12). Existing rows stay at 0 without a table rewrite; fresh databases get the column from the base schema. Old binaries keep working because they select and insert explicit columns and the default fills `revision`; they simply do not enforce CAS (and an old `pdd move` does not bump the markdown revision). Rollback needs no column drop, and dropping it later is optional.
- **CLI and JSON:** read outputs gain an additive `revision` field. Write commands that mutate an existing record require `--expected-revision`; blind writes without it are intentionally rejected after implementation, with a message pointing to the current revision. Creating a new record may omit it (expected absent).
- **Work log:** the payload and `pandorx.work_log_entry/v1` are unchanged.

## Criteria for follow-up units

**A34.2 (schema, migration, fixture, limits)**

- v12 → v13 migration tested on a temporary database, with upgrade and rollback; never on the user's database.
- Compatibility fixture: one work item present in markdown and SQLite with the same slug, one only in SQLite, and one only in markdown. Assert import/export round trip, legacy revision 0 and conflict paths.
- `pdd doctor` reports duplicate or non-numeric `Revision:` fields.
- Document the revision limit (int64) and reject overflow; keep the existing document size limit.

**A34.3 (use case)**

- CAS read-modify-write for markdown and mirror writes, with the typed conflict error and no partial write.
- Tests: two writers with the same expected revision (one wins, the other receives `actual_revision`), a no-op write keeps the revision, duplicate or invalid `Revision:` fields are rejected, import is atomic on conflict, export refuses a divergent Status, and `resolveTicket` prefers markdown.
- CLI flags, text and JSON output as in D4.

**A36.1 (execution identity)**

- Distinguish Task (mutable: slug plus revision), frozen revision (immutable snapshot captured when a run starts), job, attempt, lineage and step.
- A run records the `(slug, representation, revision)` it read; review compares the current task revision with the frozen one and reports drift instead of silently reviewing a newer plan.
- `SQLitePlanSlug` remains a mirror pointer, not identity.

**A46.1 (DTO)**

- Versioned task and run DTOs expose `slug`, `revision`, `status`, source representation and timestamps. Write requests carry `expected_revision`; conflicts return `actual_revision`; no internal struct (`board.Task`, `WorkLogEntry`, …) is serialized directly.
- The DTO states which representation a revision belongs to and never presents the mirror as authoritative.

## Consequences

- Concurrent edits are detected instead of silently lost; callers must handle conflicts.
- The mirror can be rebuilt from markdown, and stale SQLite can no longer shadow a document.
- Two revision clocks exist (markdown and SQLite) because they are two stores with independent writers; the authority rule, not the number, orders them.
- Blind-write CLI invocations stop working after implementation; scripts must read the revision first.
- Import and export stop being symmetric overwrite tools: import reconstructs, export is a guarded markdown write.
- Subtask creation becomes derivation instead of a manual second source.
- Old binaries do not enforce CAS during a rollback window.
- The work log, jobs, attempts and lineage are unchanged by this unit.

## Alternatives Considered

1. **Opaque canonical ID with the slug as alias.** Deferred: the slug already crosses every representation; an opaque ID touches every consumer and is evaluated in a later unit.
2. **SQLite as source of truth.** Rejected: the living document is human-editable, reviewed in Git and canonical per ADR 0030; the board is a cache.
3. **One shared revision counter across both stores.** Rejected: import/export would have to jump numbers or go backwards, and each store has independent writers; per-store CAS plus the authority rule is simpler and monotonic.
4. **Content hash as the CAS token.** Rejected for now: it needs a merge policy, gives no total order, and does not map cleanly to a markdown metadata field.
5. **Last-write-wins with `updated_at`.** Rejected: timestamps are informational, have clock skew and lose edits silently.
6. **Per-subtask revisions.** Deferred: the aggregate revision is enough for the current single-writer CLI; it can be added if contention is measured.
7. **Importing `pdd/tasks` into the board.** Rejected: ADR 0030 keeps the feature specification distinct from the living document.
8. **Manual subtasks alongside the checklist.** Rejected: it is the second writer the audit flagged.
9. **`--force` or automatic retry on conflict.** Rejected: it defeats CAS and hides concurrent edits.
10. **Moving `pandorx task` under `pandorx pdd` now.** Deferred: a separate CLI change with its own compatibility window.

## Sources

- `docs/architecture/task-identity-a33.md`; `pdd/progress/task-identity-audit-a33.md` §8.4, §8.6, §9.4.
- `internal/pdd/app/board/board.go`; `internal/pdd/adapters/sqlite/board_store_sqlite.go`; `internal/shared/platform/sqlite/schema_workspace.go` (`tasks`, `subtasks`); `cmd/pandorx/pdd_cmd.go`; `cmd/pandorx/task_cmd.go`; `internal/pdd/domain/pdd.go`.
- ADR 0030 (canonical PDD Kanban columns); ADR 0016 (PDD plan-driven development).
