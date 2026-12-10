# ADR 0030: Canonical PDD Kanban Columns

- **Status:** Accepted
- **Date:** 2026-11-26
- **Amends:** ADR 0016 §3 (PDD artifact structure)
- **Supersedes:** the `pdd/active/` placement of the Single Living Document introduced by commit `33e9eba`

## Context

ADR 0016 established `pdd/` as the single artifact tree. The later Single Living Document decision placed one file per work item in `pdd/active/`, but the repository already has four flat Kanban columns: `pdd/plan/`, `pdd/progress/`, `pdd/review/`, and `pdd/archive/`. Keeping `active/` as a parallel current-state location makes it unclear where new work belongs, while the scaffolder and delegate consumers have begun to recognize the Kanban columns.

The lifecycle must keep one living document per work item; moving between stages must not split its plan, evidence, and verdict into separate files.

## Decision

The four flat Kanban columns are the canonical locations for PDD living documents:

| Column | Canonical `Status:` value | Meaning |
|---|---|---|
| `pdd/plan/<slug>.md` | `plan` | Ready to start; the plan has human approval. |
| `pdd/progress/<slug>.md` | `progress` | Implementation is in development; section 8 records TDD evidence. |
| `pdd/review/<slug>.md` | `review` | Code review and gates; section 9 records the verdict. |
| `pdd/archive/<slug>.md` | `done` | Work is done and archived. |

Each item has exactly one living document with sections 1–9. The document moves through the columns; its content does not get copied into a separate file for each stage. `pdd/tasks/<slug>.md` remains the feature specification and is distinct from the living document.

`pandorx pdd move <slug> <plan|progress|review|archive>` moves a tracked document with `git mv` and changes only its `Status:` metadata to the canonical value in the table. It rejects missing and duplicated slugs and invalid columns. `pandorx pdd doctor` reports explicit Status values that are not canonical for their column; `--fix` normalizes them. Historical status vocabulary remains readable, but does not count as canonical. Documents without a `Status:` field are not findings.

New scaffolds are created in `pdd/plan/`. Delegation may refer to a living document by slug or by path in any canonical column. Existing `pdd/active/` data is read only where compatibility requires it; it is not a canonical destination for new PDD work.

## Consequences

- There is one discoverable path for every current stage, and the directory and canonical `Status:` value agree.
- `pdd move` makes lifecycle transitions explicit and reviewable in Git history.
- The plan, implementation evidence, and review verdict stay together in one document.
- Legacy `pdd/active/` documents remain accessible to readers but new PDD scaffolds do not target that location.
- Archived documents with historical status vocabulary remain readable; doctor reports and can normalize explicit values that are not canonical for their column.

## Alternatives Considered

1. **Keep `pdd/active/` as the current document location and treat columns as a view.** Rejected: it preserves competing sources of truth and makes Kanban transitions implicit.
2. **Create separate plan, apply, and review files under each column.** Rejected: it breaks the Single Living Document and separates the plan from its evidence and verdict.
3. **Move documents automatically when delegation starts or ends.** Rejected: lifecycle movement is an explicit human/workflow decision; automatic movement is outside this decision.