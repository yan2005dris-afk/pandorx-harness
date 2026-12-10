# ADR 0031: Project Memory Lifecycle and Ranking

- **Status:** Accepted
- **Date:** 2026-12-05
- **Deciders:** Pandorx Architecture Team
- **Amends:** ADR 0007 (project-memory persistence), ADR 0026 (project-memory retrieval)
- **Work item:** `memory-lifecycle-and-ranking`

---

## Context

Project memory currently persists `project.Decision` records in the workspace
database. The category `pattern` has represented both active conventions and
unadopted considerations, while the data model has no durable lifecycle marker
for proposals, review, or supersession. The same record also needs to carry
provenance and enough migration metadata to keep ambiguous legacy records out
of automatic recall until a person reviews them.

The project database is opened by path from different CLI entry points. It
does not receive the repository root, so migration safety artifacts must be
stored beside that database.

## Decision

Use `project_decisions` and `project.Decision` as the single source of truth.
Persist memory lifecycle and migration-review metadata in the record's JSON
`payload`; keep the SQL `category` column synchronized because existing search
and index paths use it.

The canonical capture categories are `decision`, `convention`, `proposal`,
`gotcha`, `constraint`, `history`, and `procedure`. The reserved `other` category
records an approved exception. `git_profile` remains supported for the existing
onboarding contract. Input aliases normalize to the capture categories. The legacy
input `consideration` maps to `proposal`; `pattern` remains an input alias for
`convention`.

The model carries a lifecycle `state` (`approved`, `proposed`, `rejected`,
`deprecated`, or `superseded`), `superseded_by`, and lifecycle provenance
(`human_confirmed`, `repository_evidence`, or `agent`). Existing records
without lifecycle fields default to `approved`; their lifecycle provenance is
derived from their existing source value.

`memory remember` saves recognized categories as `approved` with the source
and actual provenance of the entry. For an unrecognized category, the CLI
returns `category_approval_required`. An agent may retry the same declaration
with `--allow-other` after the user approves it in chat. Approving a
`proposal` records the proposal. Its adoption is recorded separately as a
`decision`.

Migration version 2 maps legacy `pattern` records provisionally to
`convention`, sets `original_category`, `migration_version`, and
`needs_review = true`, and preserves their prior state as approved. The
workspace schema version is recorded in the existing `schema_migrations`
table. Before migrating an existing database, Pandorx creates a `VACUUM INTO`
backup in the database's sibling `backups/` directory. A deterministic JSON
review snapshot in that directory includes the record ID, title, content,
source, original category, provisional category, and migration version.

## Consequences

- Search, recall, and lifecycle commands can use one project-memory record
  model and one category vocabulary.
- A legacy `pattern` is not treated as a confirmed convention until a person
  reviews its category.
- Existing project records remain readable and default to their prior
  effective approved state.
- Migration requires a writable backup directory. If the backup cannot be
  created, schema migration does not proceed.
- The backup and audit snapshot are colocated with the database because the
  SQLite opener does not know the project root.

## Alternatives Considered

1. **Keep `pattern` for both conventions and considerations.** Rejected:
   retrieval cannot distinguish an adopted rule from an unapproved idea.
2. **Move lifecycle data into a second memory table.** Rejected: it would
   split ownership and require joins or synchronization with the existing
   `project_decisions` source of truth.
3. **Store migration artifacts under repository `.pandorx/`.** Rejected:
   the database opener only receives the centralized database path and may be
   called without the repository root.
