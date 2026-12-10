# ADR 0016: PDD is the methodology, and it has one artifact tree

- **Status:** Accepted
- **Date:** 2026-10-24
- **Superseded in part by:** ADR 0027 (the `board.md` index is retired); ADR 0030 (canonical PDD work-item columns replace the `pdd/active/` placement)
- **Tracks:** consolidation of `docs/Ejecuciones/` into `docs/pdd/`

## Context

Three process trees coexisted, and none of them agreed with the other two.

**`odd/`** — the documents that describe an implementation. The disk adapter writes
there: one folder per work item, one file per stage (`plan.md`, `apply.md`,
`review.md`) and the board of the tree at the root
(`internal/orchestration/adapters/artifacts/store.go`). Fifteen feature documents
already live in `odd/tasks/`.

**`docs/process/`** — the capabilities the harness implements: `scan`, `apply`,
`coordination`. Written against the code, with the alternatives rejected in place.

**`docs/Ejecuciones/`** — a fourth, uncommitted set describing a methodology:
roles, an `/init` wizard, and a Plan → Apply → Review flow. It was the only one
that named the whole cycle, and the only one that did not survive contact with the
other two.

The damage was concrete:

- **Three artifact paths for one flow.** `pdd/plan/<feature>/faseN.md`,
  `odd/plans/<feature>.md`, and `pdd/plan/<feature>.md` all appeared, and none of
  them was the path the code writes to.
- **`apply` meant two things.** `docs/process/apply/` is how pandorx materializes
  configuration into each agent. `docs/Ejecuciones/Roles/Apply.md` was the role that
  writes production code. ADR 0015 and `coordination.md` §6 fix the first as
  orthogonal to the second.
- **The flow had no failure path.** The sequence diagram ended at "approved". No
  `correction_required` branch, no correction bound, no `escalated`. The engine
  already has all three (`internal/shared/domain/state.go`), and
  `coordination.md` §4.5 states the invariant the missing bound breaks: *without a
  cap the board is a loop with persistence*.
- **The reviewer wrote the acceptance test.** That makes it author and judge of the
  bar it enforces, and leaves nobody owning the test's maintenance.

## Decision

**PDD — Plan-Driven Development — is the methodology of the harness.** `pandorx`
implements it.

1. **The name is `Plan-Driven Development`, not `Pandorx Driven Development`.**
   A method must survive its tool; naming it after the binary makes the method
   unanswerable the day the binary changes. The plan is also what the thesis
   defends — *explicable planning* — and what the rule "no production code without
   an approved plan" puts at the centre.

   `Contract-Driven Development` was rejected: the contract is **two of the seven
   plan sections**, and in backend component generation "contract-driven" already
   means contract-first OpenAPI, so the name would collide inside its own domain.

2. **The methodology lives in `docs/pdd/`. The capabilities live in
   `docs/process/`.** One direction only: `process/` describes *how the harness does
   X*; `pdd/` describes *in what order and under which rules work happens*. A
   process document never redefines a PDD rule.

3. **One artifact tree: `pdd/`.**

   **Amended by ADR 0030:** the current work-item layout is the flat
   `pdd/plan/`, `pdd/progress/`, `pdd/review/`, and `pdd/archive/` Kanban
   columns. The historical `<work-item>/{plan,apply,review}.md` placement
   below is superseded; existing `pdd/active/` documents are compatibility
   input only.

   ```text
   pdd/
   ├── tasks/<feature>.md          # the spec, approved before code
   ├── context/project-context.md  # the 8 stages of init, with provenance
   ├── board.md                    # (retired by ADR 0027)
   └── <work-item>/{plan,apply,review}.md
   ```

   This is the shape the disk adapter already implements. `OddDirName` becomes
   `PddDirName`. A workspace that still has `odd/` keeps being read: `DefaultRoot`
   prefers `pdd/`, falls back to `odd/`, and only writes `pdd/`.

4. **The implementing role is `Implementer`, not `Apply`.** It frees `apply` for the
   configuration process and keeps `coordination.md` §6 true.

5. **Two surfaces, not one.** The human interacts in chat, in natural language. The
   orchestrator talks to the harness through MCP tools (`delegate`, `next_task`,
   `task_status`, `task_update`). `/plan`, `/apply` and `/review` are phase names,
   not commands; a parser that competes with the conversation was rejected.

6. **The implementer writes the phase acceptance test.** The reviewer audits it,
   adds adversarial cases, and never rewrites a test to make it pass.

7. **The correction cycle inherits `MaxCorrections`.** One batch of findings, one
   correction, one re-check limited to those findings, then `escalated`.

## Consequences

- Every existing document that names `odd/`, `pdd/plan/`, `odd/plans/`, `Planing` or
  `Orchestator` is stale and was updated in the same change.
- `odd/tasks/` moves to `pdd/tasks/`. The content is untouched; only the path.
- A workspace with artifacts under `odd/` keeps working, but new artifacts land in
  `pdd/`. Two trees can coexist on disk; the reader sees both through the fallback.
- `AGENTS.md` stops documenting ODD as the workflow of this repository. That is the
  highest-blast-radius edit in the change, because every agent reads it first.
- The architecture guide gains §3: the existing structure wins over the archetype.
  `pandorx` is Go and layered; an agent applying "Go ⇒ flat packages" would
  restructure seven bounded contexts for no reason.

## Verification

1. `grep -rn "odd/\|odd/plans\|pdd/plan/" docs/pdd docs/process AGENTS.md` returns
   nothing outside the historical sections of this ADR.
2. `grep -rn "OddDirName" internal/ cmd/` returns nothing.
3. `go build ./... && go test ./...` pass.
4. A workspace with `odd/<item>/plan.md` still lists that artifact through
   `DefaultRoot`.
