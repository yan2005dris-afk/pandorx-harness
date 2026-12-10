# 0027. Retire the `pdd/board.md` derived index

- **Status:** Accepted
- **Supersedes:** the index part of ADR 0016 (the `board.md` entry of the
  artifact tree)
- **Date:** 2026-11-21
- **Consulted:** ADR 0016, ADR 0023, ADR 0025, `pdd/tasks/pdd-doctor-stale-items.md`

## Context

ADR 0016 defined `pdd/board.md` as a derived index of the PDD tree. Writing it
costs tokens and noisy diffs, it duplicates what each work item document and
`git` already say, and the author deleted it by hand. The tooling kept
recreating it on every `plan scaffold`, `scaffold_work_item` and report save.

## Decision

The index is retired. The state of a work item is read from its own document
and from `git`.

- `plan scaffold`, `scaffold_work_item` and `report.Save` no longer write it;
  `BoardFileName`, `WriteBoard` and `updateBoard` are removed, and the
  `board_updated` output field is gone.
- `scope_gate` no longer treats `pdd/board.md` as an implicitly allowed path.
- The published `SKILL.md`, `AGENTS.md` and the PDD docs no longer mention it.
- The in-memory `report.Service.Board()` read model stays; it is not a file.

## Consequences

- Agents on an older published `SKILL.md` may still try to write the file; the
  updated binary republishes the skill.
- A stale `pdd/board.md` in an existing checkout is ignored and can be deleted.
