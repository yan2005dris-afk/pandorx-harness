# Task identity for product and PDD work (A33.1)

- **Status:** Proposed (not approved; no migration)
- **Date:** 2026-12-17
- **Observed base:** `origin/develop` at `98f4c98`
- **Related epic:** [#67 — A33 Identidad de tareas de producto y PDD](https://github.com/yan2005dris-afk/pandorx-harness/issues/67)
- **Full inventory:** [pdd/progress/task-identity-audit-a33.md](../../pdd/progress/task-identity-audit-a33.md)

This record decides how the existing task identities relate. It is an audit
proposal: it defines no schema, no migration and no code.

## Context

The repository uses the word "task" for six different things, and they
already meet each other in the same SQLite database:

| Representation | Identity | Where |
|---|---|---|
| Product task (work log entry) | `WorkLogEntry.ID`: `wl_<hex>`, or the slug when delegate resolves a PDD ticket | `internal/project/domain/worklog.go:109-173`; `internal/orchestration/app/delegate/service.go:1038-1040` |
| PDD board task | `task-<slug>`, slug unique | `internal/pdd/app/board/board.go:38-50`; `internal/pdd/adapters/sqlite/board_store_sqlite.go:39-41` |
| PDD board subtask | `<taskID>-sub-<seq>` | `internal/pdd/app/board/board.go:53-66`; `board_store_sqlite.go:137-139` |
| PDD feature document | slug (file name); `Status: active` | `pdd/tasks/<slug>.md`; `internal/pdd/app/plan_scaffold/service.go:222-277` |
| PDD living document | slug + column; `Status:` canonical | `pdd/{plan,progress,review,archive}/<slug>.md`; ADR 0030 |
| Execution | `job-...`, `da_...`, lineage hex, `s_...` step | `internal/project/domain/delegate_job.go`; `delegate_attempt.go:9-43`; `internal/orchestration/domain/lineage.go:34-111` |

Two more layers name tasks without being tasks: the relations index
(`pdd_feature`, `pdd_task` as `feature#T1`, `pdd_spec`, `pdd_work_item`,
`pdd_plan`, `pdd_apply`, `pdd_review`; `internal/project/app/relations/types.go:23-36`)
and the artifacts store (`WorkItemRef`; `internal/orchestration/adapters/artifacts/store.go:281-294`).

Today the link between them is a string convention (the slug) plus three
partial references: `DelegateJob.TicketID` points at the work-log entry
(`internal/project/domain/delegate_job.go:81-83`), `Lineage.SQLitePlanSlug`
points at the board task (`internal/orchestration/domain/lineage.go:73-74`),
and `pandorx status` joins board tickets to work items by slugifying the
ticket title (`internal/project/app/status/service.go:58-73`). The board's
`lineage_id`/`chat_session_id` and the subtask's `job_id`/`step_id` are
declared but never written by production code.

## Decision drivers

1. **Storage semantics must hold.** The board is a mutable mirror of markdown
   (`UpsertTask` overwrites; `internal/pdd/adapters/sqlite/board_store_sqlite.go:51-68`).
   The work log is append-only (`project_work_log`;
   `internal/shared/platform/sqlite/schema_workspace.go:122-131`) and its domain
   tests forbid copying run state (`internal/project/domain/worklog_contract_probe_test.go:92-113`).
2. **States are not the same vocabulary.** PDD columns use plan/progress/review/done;
   the work log uses open/in_progress/done/blocked; jobs, attempts and lineages
   have their own state machines.
3. **Consumers differ.** Kanban tooling, markdown documents and `pandorx task`
   read the board; agents, `next_task` and `delegate` read the work log.
4. **Compatibility.** Existing markdown columns, SQLite rows, JSON payloads and
   CLI output are contracts (see §8.6 of the inventory).
5. **No migration in this decision.** The issue asks for a proposed ADR.

## Options

### Option 1 - Separate and link (recommended)

Keep each model in its layer and make the relation explicit: a canonical
external key, stable per-representation IDs, typed references between them and
one resolver with declared precedence. No model absorbs another.

- Preserves both storage invariants and every current consumer.
- Makes the existing implicit links auditable and removes joins by title.
- Requires deciding the canonical key and the authority for mutable fields.

### Option 2 - Extend one of the models

**2a. Extend the PDD board task.** Add revision/`expected_revision` (A33.2) and
more execution references to `board.Task`. This is reasonable for the board's
own concurrency problem, but not to absorb the work log: it would keep mixing
plan, review and run state in one mutable row, which the work-log probes
explicitly reject for the product side.

**2b. Extend the work-log entry.** Add subtasks, mutable status, PDD columns or
revision to `WorkLogEntry`. Rejected: it breaks the append-only log, needs a v2
of `pandorx.work_log_entry/v1` (`internal/project/domain/worklog.go:177-241`),
and duplicates the board instead of linking to it.

### Option 3 - Merge into one Task aggregate

One `Task` replacing `board.Task`, `WorkLogEntry` and possibly part of the
lineage. Rejected for now: it forces a migration between opposite storage
semantics, rewrites the CLI/MCP contracts, and contradicts ADR 0030's
document-centric PDD model. The evidence does not show that one model can
carry plan, execution and review state without becoming the union of all of
them.

## Evaluation

| Criterion | 1. Separate and link | 2a. Extend board | 2b. Extend work log | 3. Merge |
|---|---|---|---|---|
| Preserves storage invariants | Yes | Yes for the board, silent about the work log | No (append-only) | No (one side loses) |
| Preserves consumers | Yes | Mostly | Breaks probes and payload | Breaks CLI/MCP and docs |
| Identity ambiguity | Resolved by an explicit link | Partial | Partial | Resolved but at migration cost |
| Migration required | None | Additive columns | Payload v2 | Data migration |
| Reversible | Yes | Yes | No | No |
| Fits A33.2 | Yes: revision on the mutable side | Yes | Adds revision to an immutable log | Undefined |

## Recommendation

**Separate and link.** Concretely, the next units should define (not this one):

1. **Canonical external key.** The slug is the only key already shared by
   markdown, board (`task-<slug>`) and work-log PDD tickets. It should be
   declared canonical for PDD-originated work, or replaced by an opaque ID with
   the slug as alias. Product-only work keeps its `wl_` ID.
2. **Per-representation IDs, never reused.** `task-<slug>`, `<taskID>-sub-<n>`,
   `wl_<hex>`, `job-...`, `da_...`, lineage and step IDs keep their own
   namespaces; no consumer infers one from another.
3. **Typed references instead of title joins.** Ticket → work-log entry,
   lineage → task revision, subtask → job/step, job → ticket. `pandorx status`
   must stop joining by `Slug(title)`.
4. **One resolver with declared precedence.** `resolveTicket`
   (`internal/orchestration/app/delegate/service.go:1024-1069`) must either
   reject conflicts or state which representation wins. Today SQLite silently
   shadows the work log and markdown.
5. **One authority for mutable fields.** Either the markdown living document or
   the SQLite mirror owns `Status`/content; import/export must not overwrite
   both ways.
6. **The work log stays append-only.** Revision and conflict control belong to
   the mutable representation (A33.2), not to the log.

## Consequences

- No migration: existing documents, rows and payloads remain valid.
- A33.2 is confirmed but narrowed to the mutable side (board row and markdown
  `Status`), with an explicit authority rule.
- A34.1 gets the inventory and compatibility criteria as input; A34.2/A34.3
  wait for A33.2.
- A36.1 must distinguish task, frozen revision, job, attempt, lineage and step;
  A46.1 needs a versioned DTO instead of exposing internal structs.
- The implicit links (`TicketID`, `SQLitePlanSlug`) are kept as references, not
  promoted to shared identity.

## Non-goals

- No schema change, no data migration, no CLI rename in this unit.
- No new `Task` aggregate and no change to the job/attempt/lineage models.
- No decision on `pdd/tasks` import into the board or on subtask derivation from
  `## Tasks`; both are open questions in the inventory.

## Follow-ups

- **A33.2:** immutable task revision and conflicts, scoped to the mutable
  representation with `expected_revision` and domain tests.
- **A34.1:** CRUD contracts, compatibility fixture and limits.
- **A36.1:** ExecutionRun identity and boundaries.
- **A46.1:** Task/Run DTO for Studio.

## Open questions

The seven questions are listed in §9.4 of the inventory. The blocking ones for
the next unit are the canonical key, the authority between markdown and SQLite,
and the scope of A33.2. They are resolved by
[ADR 0033](../decisions/0033-task-revision-and-authority.md).
