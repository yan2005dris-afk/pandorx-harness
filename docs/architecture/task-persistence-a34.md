# Task persistence and CRUD contracts (A34.1)

- **Status:** Informative audit (no decision, no migration, no production code)
- **Date:** 2026-12-17
- **Observed base:** `feat/task-persistence-a34`, stacked on `feat/audit-task-identity-a33` (`b15329b`)
- **Related epic:** [#68 - A34 Persistencia y casos de uso de tareas](https://github.com/yan2005dris-afk/pandorx-harness/issues/68)
- **Inputs:** [A33 identity audit](task-identity-a33.md), [ADR 0033](../decisions/0033-task-revision-and-authority.md), ADR 0030
- **Full plan and evidence:** [`pdd/progress/task-persistence-a34.md`](../../pdd/progress/task-persistence-a34.md)
- **Compatibility fixture:** [`fixtures/task-persistence/v1/`](fixtures/task-persistence/v1/README.md)

A33 answered *what a task is* and ADR 0033 fixed the revision and authority
contract. This audit answers *how tasks are stored, written, imported and
limited today*, so A34.2/A34.3 can implement that contract without breaking
existing tasks. It does not repeat the identity decisions.

## 1. Schema

Source: `internal/shared/platform/sqlite/schema_workspace.go`.

| Table | Columns and constraints | Evidence |
|---|---|---|
| `tasks` | `id TEXT PRIMARY KEY`, `slug TEXT NOT NULL UNIQUE`, `title`, `plan_markdown` (default `''`), `status` (default `'plan'`), `chat_session_id`, `lineage_id`, `review_verdict`, `created_at`, `updated_at` | `schema_workspace.go:321-332` |
| `tasks` index | `idx_tasks_status ON tasks(status, updated_at DESC)` | `schema_workspace.go:334` |
| `subtasks` | `id TEXT PRIMARY KEY`, `task_id` FK, `seq`, `title`, `description`, `role` (default `implementer`), `status` (default `pending`), `job_id`, `step_id`, `evidence`, `created_at`, `updated_at` | `schema_workspace.go:336-350` |
| `subtasks` constraints | FK `ON DELETE CASCADE`; no `UNIQUE(task_id, seq)`; index `idx_subtasks_task(task_id, seq)` | `schema_workspace.go:349`, `:352` |

- The workspace schema version is **12** (`engine.go:24`). A new workspace
  gets the DDL directly; an existing one is migrated inside one transaction
  that claims the version first (`engine.go:301-347`). `migrateDelegationAttemptsTx`
  (`engine.go:374-...`) is the pattern to follow for an additive column.
- Before migrating an existing workspace, `initSchema` makes a `VACUUM INTO`
  backup beside the database (`engine.go:231-249`;
  `workspace_memory_backup.go:12-30`).
- There is **no CHECK constraint on either status column**, and no revision,
  version or hash column. Status vocabularies are conventions of the callers,
  not of the database.

## 2. Repository and CRUD surface

The board port exposes only upserts and reads (`internal/pdd/app/board/board.go:68-75`):

| Operation | Implementation | Notes |
|---|---|---|
| `UpsertTask` | `board_store_sqlite.go:27-69` | `INSERT ... ON CONFLICT(slug) DO UPDATE` (`:51-64`). Overwrites `title`, `status`, `updated_at`; keeps non-empty `plan_markdown`, `chat_session_id`, `lineage_id`, `review_verdict`. No expected revision. Returns `GetTaskBySlug` after writing (`:68`). |
| `GetTaskBySlug` | `board_store_sqlite.go:71-94` | Two queries without a transaction: the task, then its subtasks (`:88-92`). |
| `ListTasks` | `board_store_sqlite.go:96-125` | Does not load subtasks; ordered by `updated_at DESC`. |
| `UpsertSubtask` | `board_store_sqlite.go:127-171` | `ON CONFLICT(id)` (`:152-166`); the ID is derived as `<taskID>-sub-<seq>` (`:137-139`). Keeps non-empty `job_id`, `step_id`, `evidence`. |
| `ListSubtasks` | `board_store_sqlite.go:173-196` | Ordered by `seq`. |

- **There is no `Delete` operation** in the port or the adapter. Rows disappear
  only through raw SQL, including the FK cascade covered by
  `phoenix_pdd_schema_test.go:28-54`.
- `updated_at` is always `now` on write (`board_store_sqlite.go:45-49`,
  `:146-150`), so it is informational, never a concurrency token. The upsert is
  one statement, but nothing above it is transactional: `pandorx task subtask`
  reads the parent and writes the child in two statements
  (`cmd/pandorx/task_cmd.go:176-188`).

## 3. CLI surface

`pandorx task` (`cmd/pandorx/task_cmd.go:14-28`) is the board command:

| Command | Lines | Flags | Output |
|---|---|---|---|
| `task create` | `:30-69` | `--workspace --slug --title --status --json` | Upsert; text `slug [status] title` or `board.Task` JSON |
| `task list` | `:71-108` | `--workspace --status --json` | `{count, tasks}` JSON or one line per task |
| `task show <slug>` | `:110-155` | `--workspace --db --json` | `board.Task` plus its subtasks |
| `task subtask` | `:157-208` | `--workspace --slug --seq --title --role --status --evidence --json` | Upsert of the child |
| `task import-pdd` | `:210-242` | `--workspace --json` | `ImportResult` |
| `task export-pdd` | `:244-277` | `--workspace --slug --json` | `ExportResult` |

- `task create` is explicitly "create or update" (`:35`): there is no separate
  update command and no `--expected-revision` anywhere.
- `task show --db <path>` opens an arbitrary database with
  `sqlite.Open(path, ScopeWorkspace)` (`:122-131`), which **runs schema
  initialization and any pending migration on that file**. A read command can
  therefore migrate a database it did not create.
- The markdown side is `pandorx pdd`: `move` (`pdd_cmd.go:31-116`), `doctor`
  (`:136-225`), `validate plan` (`plan_cmd.go:28-52`), and `list/read/next`
  (`pdd_items.go:12-70`). `pdd move` rewrites only `Status:`
  (`pdd_cmd.go:90-116`; `status_file_git.go:14-...`) and refuses documents with
  more than one Status field (`:90-92`), but has no revision check.
- `pandorx pdd next` claims work-log tickets for a role
  (`pdd_items.go:16-18`, `:51-69`; `next_task.go:42-133`); it does not hand out
  board tasks.

### MCP

No MCP server or tool exposes PDD task CRUD in this repository. The MCP SDK
dependency (`modelcontextprotocol/go-sdk` in `go.mod:12`) is used only by the
governance health probe (`internal/governance/adapters/mcp/health_probe.go`).
The "CLI/MCP" criterion resolves to **CLI only** today; any MCP tool would be a
new surface, not an existing contract to preserve.

## 4. Import and export

Both live in `internal/pdd/app/board/board.go`.

**`import-pdd` (markdown -> SQLite), `:100-150`**

- Scans only `pdd/{plan,progress,review,archive}` (`:102-110`); `pdd/active` and
  `pdd/tasks` are ignored.
- For every file: slug from the file name, title from the first `# ` heading
  with the `Plan: ` prefix stripped (`:126-132`, `:152-164`), `PlanMarkdown` =
  the whole file, `Status` = **the column's status, not the document's
  `Status:`** (`:133-141`).
- One upsert per file, no transaction around the loop: a failure leaves the
  previous files imported (`:134-144`).
- The same slug in two columns is imported twice; the last column wins
  (`archive` is last).
- It never reads `Status:` or `Revision:`, so a document whose metadata
  contradicts its directory is imported as-is.

**`export-pdd` (SQLite -> markdown), `:172-213`**

- Column from the mirror status (`statusToColumnDir`, `:215-226`), then it
  **overwrites** `pdd/<column>/<slug>.md` (`:199-208`).
- Body = `PlanMarkdown`, or a stub `# Plan: <title>` + `Status:` when empty
  (`:228-235`), plus `## Subtasks (SQLite)` and `## Veredicto` sections
  (`:236-248`).
- It never looks for the document in another column: if the mirror moved to
  `done` while the document still lives in `progress/`, export creates a second
  `pdd/archive/<slug>.md` and leaves the first behind. Because `PlanMarkdown`
  embeds the original `Status:` line, the new file can contradict its column.

## 5. Readers and precedence

- `resolveTicket` (`internal/orchestration/app/delegate/service.go:1024-1069`)
  tries: SQLite board (`:1029-1042`) -> work-log board (`:1044-1058`) ->
  markdown file (`:1060-1064`). SQLite shadows an existing document. The
  markdown path accepts `pdd/<column>/<slug>.md` and
  `pdd/active/<slug>/plan.md` (`:1123-1159`).
- Review resume re-reads the plan from SQLite through `Lineage.SQLitePlanSlug`
  (`service.go:801-844`), and `pandorx status` joins board tickets to work items
  by slugifying the ticket title (`internal/project/app/status/service.go:58-73`).
- `pdd list/read` read the columns and legacy `active/` through
  `WorkItemRef` (`internal/orchestration/adapters/artifacts/store.go:281-294`,
  `:296-424`, `:428-...`).
- `pdd search` and the relations index parse `## Tasks` checkboxes
  independently (`pddsearch.go:20-24`, `:48-51`, `:104-162`;
  `pdd_index.go:20-24`, `:117-154`), while `subtasks` in SQLite is a third
  representation written only by the CLI.

## 6. Limits

| Surface | Limit | Evidence |
|---|---|---|
| Plan validation (`pdd validate plan`) | 2 MiB file | `pdd_plan_validator.go:14-15`, `:374-406`; `plan_cmd.go:28-52` |
| `pdd doctor` | 500 items per directory, 1 MiB per file | `pdd_doctor/service.go:11-13`, `:45-54`; `workspace_reader_git.go:16-21`, `:113-123` |
| Board import/export | none (whole file read/written) | `board.go:127-131`, `:206-208` |
| Board tables | none beyond SQLite defaults; no row cap | `schema_workspace.go:321-352` |
| Future `revision` | int64, overflow rejected (ADR 0033) | `0033-task-revision-and-authority.md:127` |
| Slug grammar | `^[A-Za-z0-9][A-Za-z0-9_-]*$` | `pdd_cmd.go:29`; `service.go:1071` |

## 7. Gaps

| ID | Gap | Evidence | Impact | Candidate owner |
|---|---|---|---|---|
| G1 | Blind upserts: no CAS, no expected revision | `board_store_sqlite.go:51-64`, `:152-166` | Lost concurrent edits | A34.2/A34.3 |
| G2 | No delete operation in the port, adapter or CLI | `board.go:69-75`; no `Delete` in `internal/pdd` | ADR 0033's delete rule has no surface | A34.3 (decide) |
| G3 | Status is not validated at the store | `schema_workspace.go:326`, `:343`; no CHECK, no domain validator | Arbitrary strings persist (`board.TaskStatus` is only a type) | A34.2 |
| G4 | No `UNIQUE(task_id, seq)` on subtasks | `schema_workspace.go:336-352` | Duplicate seq possible if a caller supplies another ID; D7 reconciliation needs the key | A34.2 |
| G5 | Import ignores the document's `Status:` and never compares it with the column | `board.go:133-141` | A contradicting document is imported silently | A34.3 |
| G6 | Import is not atomic | `board.go:134-144` | Partial mirror after an error; ADR D10 requires whole-import abort | A34.3 |
| G7 | Duplicate slug across columns: last one wins | `board.go:102-148` | Lost document | A34.3 |
| G8 | Export can create a duplicate document in another column and overwrite a divergent `Status:` | `board.go:199-208`, `:228-235` | Data loss / two documents per slug | A34.3 |
| G9 | Export appends `## Subtasks (SQLite)` and `## Veredicto` to the living document | `board.go:236-248` | The living document gains board-owned sections on every export | A34.3 |
| G10 | `GetTaskBySlug` reads task and subtasks without a transaction; upsert returns a read-after-write | `board_store_sqlite.go:68`, `:88-92` | Torn reads under concurrency | A34.2 |
| G11 | `task show --db` migrates an arbitrary database | `task_cmd.go:122-131`; `engine.go:226-369` | A read command mutates a foreign file; v13 would run there too | A34.2/A34.3 |
| G12 | Work-log entries dropped silently (`_ =` on validation errors) | `run_flow/service.go:288-311`; `worklog.go:177-243` | Missing `orchestrator_cost` and lineage-state entries | A34 (D8) |
| G13 | `revision` already names another aggregate: `Lineage.PlanRevisions` with its own CAS check | `lineage.go:45-46`, `:181-243`; `run_flow/service.go:700-701` | Naming confusion between plan approval and task revision | A34.2/A34.3 |
| G14 | Markdown and mirror can disagree with no conflict path, and `status` joins by title | `board.go`; `status/service.go:58-73` | Stale or duplicated state | A34.3 |
| G15 | No `Revision:` parser, no doctor rule, no overflow handling | `pdd.go:60-147` (only Status); `pdd_doctor/finding.go:8-14` (R1-R4) | ADR 0033 markdown side does not exist yet | A34.2 |

By design, not a gap: `pdd/tasks/*.md` stays out of the board (ADR 0033 D9) and
`pandorx task` keeps its name (D6).

## 8. Compatibility fixture

[`fixtures/task-persistence/v1/`](fixtures/task-persistence/v1/README.md) holds
data only: a workspace with same-slug, markdown-only, divergent-status, legacy
`active/` and feature-spec items; v12/v13 SQL seeds with a board-only row and
subtasks; and an invalid workspace with duplicate, non-numeric and overflowing
`Revision:` fields. A34.2/A34.3 tests copy it into temporary directories; the
user's database is never opened.

## 9. Scope of A34.2 and A34.3

**A34.2 (schema, migration, fixture, limits) - confirmed.** Update the base DDL
(`schema_workspace.go:321-332`), bump `workspaceSchemaVersion` to 13
(`engine.go:24`) and add `migrateTaskRevisionTx` following
`engine.go:330-347`, with the automatic pre-migration backup
(`engine.go:231-249`) as part of the expectations. Test upgrade and rollback on
a temporary database built from `workspace_v12_seed.sql`; rollback means an
old-shaped reader (explicit column list) still works, not dropping the column.
G3, G4, G10 and G11 are schema/read-path items that belong here or need an
explicit deferral; G11 must be decided (either `task show --db` stops opening
read-write, or the migration on read is documented as intended). `pdd doctor`
gains R5 for duplicate, non-numeric and overflowing `Revision:` fields
(`workspace_invalid/`), and the int64 limit is documented.

**A34.3 (use case) - confirmed.** CAS read-modify-write for markdown and
mirror, the typed `RevisionConflictError`, CLI flags/text/JSON and the test
list of ADR 0033 (`0033-task-revision-and-authority.md:129-133`). G5-G9, G14
and G15 are the import/export/authority work; G6 (atomic import), G7
(duplicate slug) and G8 (duplicate document on export) should be explicit
acceptance criteria, not side effects. `resolveTicket` preference is a
behavior change for delegate, including the review-resume path
(`service.go:801-844`); both need tests. G2 (delete) must be decided:
implement `task delete` with CAS or defer it explicitly, since ADR 0033
already defines its semantics. G12 (work-log drops) is required by D8 but is
in neither unit's criteria; a separate A34.4 keeps each PR under 600 lines
(it is a `run_flow` change, not a board change). G13 is a naming rule: task
revision is `tasks.revision` / `Revision:`; the plan-approval counter keeps
`PlanRevision`.

## 10. Risks and open questions

- A v13 migration runs on every workspace open, including `task show --db`
  (G11). Tests must use temporary databases and the backup path must be
  documented.
- Flipping `resolveTicket` to markdown-first can make a stale document shadow a
  newer mirror; the authority rule says that is correct, but the failure mode
  changes and needs a regression test.
- After A34.3 blind writes stop working; scripts that call `task create` as an
  update will need `--expected-revision`.
- Export currently loses data (G8/G9); tightening it changes CLI behavior that
  `task_cmd_test.go:38-40` already observes.

Open questions:

1. Does `pandorx task show --db` survive the "no direct SQLite client access"
   criterion, or is it removed/gated in A34.3?
2. Delete: implement in A34.3 or defer with a note in the ADR follow-up?
3. Export of board-only rows (S2): materialize a document or skip them as
   outside the mirror?
4. Which revision does `pandorx task show` print when both stores exist? It
   reads SQLite only today; the DTO must state the representation.
5. Does the D8 work-log fix get its own unit (recommended) or land in A34.3?

## Sources

Evidence is cited inline; the full plan with the file-by-file inventory is
[`pdd/progress/task-persistence-a34.md`](../../pdd/progress/task-persistence-a34.md),
with ADR 0030, [ADR 0033](../decisions/0033-task-revision-and-authority.md) and
the [A33 audit](task-identity-a33.md) as decisions.
