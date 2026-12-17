# Task persistence compatibility fixture (A34.1)

Data-only fixture for the A34.2/A34.3 tests of
[ADR 0033](../../../../decisions/0033-task-revision-and-authority.md): a small
PDD workspace, two SQL seeds and one invalid workspace. Consuming tests copy
each file into a temporary directory; nothing is read from the repository in
place.

| Path | Content |
|---|---|
| `workspace/pdd/...` | Valid living documents for the compatibility scenarios |
| `workspace_invalid/pdd/review/...` | Documents the revision parser must reject |
| `workspace_v12_seed.sql` | Pre-migration shape (v12): `tasks`/`subtasks` without `revision` |
| `workspace_v13_seed.sql` | Post-migration rows: `tasks.revision` populated |

`workspace_v12_seed.sql` creates only the board tables and the
`schema_migrations` marker; opening the database with the current binary
creates the rest of the schema and runs the v12 -> v13 migration on `tasks`.
`workspace_v13_seed.sql` is applied after that migration.

## Scenarios

| ID | Markdown | SQLite row | Expected under ADR 0033 |
|---|---|---|---|
| S1 | `pdd/progress/dual-store-item.md` (no `Revision:`) | `task-dual-store-item`, `progress` | Import updates the mirror with CAS; export requires the markdown expected revision and keeps `Status: progress`; `resolveTicket` prefers the document |
| S2 | absent | `task-sqlite-only-item` | Import reports it as outside the mirror and never deletes it; export materializing it is an open question |
| S3 | `pdd/plan/markdown-only-item.md` | absent | Import creates the row; export has nothing to write |
| S4 | `pdd/progress/divergent-status-item.md` (progress) | `task-divergent-status-item`, `plan` | Export refuses with a conflict; import reconciles the mirror to the document |
| S5 | `pdd/active/legacy-item/plan.md` | absent | `resolveTicket` still accepts the legacy path; board import ignores `pdd/active` |
| S6 | `pdd/tasks/feature-item.md` | absent | Never imported into the board (D9); search and relations keep indexing it |
| S7 | S1's `## Tasks` (T1, T2) | `-sub-1` (job/step/evidence), `-sub-3` (job, undeclared) | seq 1 keeps its execution fields, seq 2 is created, seq 3 is reported and needs an explicit prune |
| S8 | S1 (no `Revision:` = 0) | `workspace_v13_seed.sql`: `revision = 5` | The two clocks are independent (D3); the authority rule, not the number, orders them |

Invalid workspace: V1 duplicate `Revision:`, V2 `Revision: three`, V3
`9223372036854775808` (int64 + 1). A rejected document writes no mirror row
(D2) and `pandorx pdd doctor` reports it.

## Consumption rules

- Copy `workspace/` (and optionally `workspace_invalid/`) into `t.TempDir()`;
  apply the SQL seed before opening the database; never open the user's
  project database.
- Timestamps and seed bodies are arbitrary: assert semantically. Export
  appends sections, so a round trip is asserted on the header and preserved
  body, not on the whole file.
