# ADR 0039: Versioned refinement proposals and idempotent approvals

- **Status:** Proposed (for human approval; no implementation)
- **Date:** 2026-12-18
- **Deciders:** Pandorx project owner
- **Work item:** `versioned-refinement-a35` (A35.1/A35.2, epic #69)
- **Related:** [ADR 0033](0033-task-revision-and-authority.md), ADR 0030, ADR 0016, ADR 0013; [A35 audit](../architecture/versioned-refinement-a35.md), [A33](../architecture/task-identity-a33.md), [A34](../architecture/task-persistence-a34.md), [A37.1](../architecture/chat-sessions-a37.md) audits
- **Extends:** ADR 0033 to the proposal that precedes a task revision, without changing its authority rule.

## Context

A dialogue produces refinement proposals for a PDD work item (a planner
draft, a review of the implementation, an adjustment of the plan), but the
proposal and its decision exist only inside a lineage:

- `PlanRevision` is decided by `DecidePlan`, which mutates `Decision` in place
  (`internal/orchestration/domain/lineage.go:181-247`).
- The review checkpoint (`awaiting_review_approval`) records no revision,
  decision or feedback (`internal/orchestration/app/run_flow/service.go:209-241`;
  `cmd/pandorx/review_approval_cmd.go:18-130`).
- Lineage persistence is a blind upsert
  (`internal/orchestration/adapters/sqlite/lineage_store_sqlite.go:37-81`), so two
  concurrent approvals can both run work.
- `tasks.lineage_id`, `review_verdict` and `chat_session_id` exist but nothing
  writes them (`internal/shared/platform/sqlite/schema_workspace.go:337-353`;
  `internal/pdd/adapters/sqlite/board_store_sqlite.go:96-118`).
- Delegation jobs already solve retry duplication with an idempotency key, a
  request hash and a partial UNIQUE index (`schema_workspace.go:153,186`;
  `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:206-231`).

## Decision

A refinement proposal is a numbered, immutable revision of an existing
checkpoint; an approval is a durable, idempotent command decision; the approved
proposal is projected into the task revision under ADR 0033.

### D1. Reuse the existing checkpoints as the proposal source

The proposal ledger is `Lineage.PlanRevisions` plus the review checkpoint. A
proposal is `(lineage_id, kind, revision)` (`kind` = `plan` or `review`) and
references its sealed step by `step_id` and `output_hash`. No second proposal
store is created. A new revision supersedes the previous one; a recorded
revision is never edited. `PlanRevision.Decision` becomes a projection kept for
compatibility and the planning-only gate (`lineage.go:463-468`).

### D2. Only an explicit command action approves

`/planner approve|changes|reject`, `pandorx review approve|reject|request-changes`
and `pandorx run --plan-decision` are the only approval surfaces. A message,
comment, job answer or natural-language sentence never decides
(`docs/pdd/README.md:158-167`; `docs/pdd/roles/orchestrator.md:47-52`).

### D3. Approvals are durable rows with an idempotency key

`refinement_approvals` stores `lineage_id`, `proposal_kind`, `proposal_revision`,
`task_slug`, `decision`, `feedback`, `idempotency_key`, `request_hash`, `state`
(`pending|applied`), `task_revision` and timestamps. The key is client-supplied
or deterministically derived from the proposal identity and decision.
`UNIQUE(idempotency_key)` makes a retry return the stored approval;
`UNIQUE(lineage_id, proposal_kind, proposal_revision)` allows one decision per
proposal revision. Same key with another request hash is a typed conflict, like
`ErrIdempotencyConflict` for jobs.

### D4. An approval is applied at most once, with explicit recovery

Only the first writer of the approval row runs the work (implementer, lenses or
correction). A retry returns the stored result and runs nothing. A process that
dies before the work leaves it `pending`; an explicit retry reconciles from the
persisted lineage (already decided means mark applied; not decided means apply).
A process that dies after the work started resumes through the existing
checkpoint state, not through a second approval.

### D5. The approved proposal is projected into the task revision

The markdown living document is authoritative: `Revision = expected + 1` and the
approved plan/verdict section under the existing lock and CAS
(`internal/pdd/app/pdd_doctor/adapters/git/revision_file.go:15-86`). The SQLite
mirror is updated under its CAS (`tasks.revision`, `lineage_id`,
`review_verdict`, `chat_session_id`) (`board_store_sqlite.go:68-126`). A retry
with the same key never increments again; a crash between markdown and mirror
is reconciled by `import-pdd` (ADR 0033 D10). `tasks.revision` and
`proposal_revision` are different counters and are never compared as one
(A34 G13).

### D6. A pending proposal is bound to its conversation and task

The proposal carries `task_slug` and, when known, `chat_session_id`. The TUI
stops recovering "the latest awaiting lineage in the workspace"
(`cmd/pandorx/setup_flow.go:121-150`) and asks for the pending proposal of the
current conversation/task. Chat messages that carry a proposal write the
existing `TaskID`/`LineageID` fields through the production adapter
(`internal/chat/domain/chat.go:54-79`; `cmd/pandorx/setup_chat.go:176-195`).

### D7. Boundaries

`pdd/tasks/<slug>.md` stays a human-authored specification, not versioned by
this contract (ADR 0033 D3); the versioned artifact is the living document.
`review_verdict` keeps the review dictamen; the approval lives in
`refinement_approvals` (plan section 12 records the alternative). No code closes
GitHub issues. No MCP surface is added.

## Compatibility and migration

Additive workspace migration v17 -> v18 (new table and indexes) with the
existing backup and idempotent mechanism. Old binaries ignore the table.
Lineages without approvals stay readable because the checkpoint decision remains
in the payload. CLI output gains additive fields (`approval_id`,
`idempotency_key`, `proposal_revision`, `task_revision`) and deciding commands
accept `--approval-key` with a deterministic default. `pandorx.chat/v2` is
unchanged; only the TUI adapter fills fields it already has.

## Consequences

- A retry cannot duplicate an approval or re-run the implementer/lenses.
- The board can show which lineage approved which task revision; `review_verdict`
  stops being dead.
- Two counters coexist (proposal and task revision) with one authority rule.
- A pending plan can only be decided from the conversation that produced it.
- One additive table to migrate; ignoring it is a valid rollback.

## Alternatives Considered

1. **A new proposal document tree under `pdd/`.** Rejected: duplicates the checkpoint, sealed steps and decision surface.
2. **Approvals only in the lineage payload.** Rejected: no atomic uniqueness; concurrent retries duplicate work.
3. **Rely on the state check alone.** Rejected: TOCTOU, not idempotency.
4. **Approval by natural-language comment.** Rejected: unattributable (ADR 0013).
5. **Use `tasks.revision` as the proposal revision.** Rejected: different aggregates and writers (ADR 0033).
6. **Close the epic issue when the approval is applied.** Rejected: closure stays human.

## Criteria for follow-up units

**A35.1:** ledger with `UNIQUE(idempotency_key)` and one decision per proposal
revision; same key + hash returns the row, same key + different hash is a typed
conflict. Plan and review checkpoints consume it: a replay runs no provider and
appends no step. A pending proposal is scoped to its conversation/task; an
ordinary message decides nothing. Two concurrent approvals: exactly one applies,
tested with two independent SQLite connections.

**A35.2:** one applied approval produces exactly one task revision increment in
markdown and mirror, writing `lineage_id` and `review_verdict`. A retry after a
full or partial apply never increments again; a crash between markdown and
mirror is repaired by import. `pandorx task show`/`pdd` expose the approval and
the revision it produced; `pdd doctor` reports a `pending` approval whose
proposal is already decided, or a mirror that lags the document.

## Implementation notes (WU5)

- **R6 is advisory and read-only.** It reports a pending approval whose proposal
  is already decided or already marked in the living document, and an applied
  approval whose mirror row is missing, has no `lineage_id` or points at another
  lineage or verdict. It is never auto-fixed and never migrates the database.
- **R6 compares the projection, not the counters.** The revision clocks of
  ADR 0033 D3 are independent: R6 reads the document's approval marker, the
  ledger and the mirror's link fields, never `Revision:` vs `tasks.revision`.
- **The read surface is `pandorx pdd approvals`.** `task show` prints the newest
  approval in text and keeps its JSON shape. Plan and review approvals share one
  projector (D5).

## Sources

- `docs/architecture/versioned-refinement-a35.md` and the audits it cites; ADR 0033, ADR 0030, ADR 0016, ADR 0013.
- `internal/orchestration/{domain/lineage.go,app/run_flow,adapters/sqlite/lineage_store_sqlite.go}`; `internal/pdd/{domain,app/board,adapters/sqlite,app/pdd_doctor}`; `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go`; `internal/shared/platform/sqlite/schema_workspace.go`.
