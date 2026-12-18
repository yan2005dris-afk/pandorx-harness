# ADR 0042: Human checkpoint answers: identity, idempotency and separation from approvals

- **Status:** Proposed (for human approval; no implementation)
- **Date:** 2026-12-18
- **Deciders:** Pandorx project owner
- **Work item:** `human-checkpoints-a38` (A38.1/A38.2, epic #72)
- **Related:** [ADR 0032](0032-local-ipc-account-trust-boundary.md), [ADR 0033](0033-task-revision-and-authority.md), [ADR 0039](0039-versioned-refinement-approvals.md), [ADR 0040](0040-execution-run-authorization.md); [A38 audit](../architecture/human-checkpoints-a38.md), A35, A37
- **Extends:** ADR 0039 to the input-question checkpoint without changing the approval ledger.

## Context

A Job can pause in `needs_input` with a typed question and in
`awaiting_review_approval` with sealed work. Four callers answer the input
question (`job answer`, `job watch`, `job stdio`/broker and the `delegate`
application path), two of them bind the answer only to the job state, none
records a command id, and two record a human answer as `child_checkpoint`
(`docs/architecture/human-checkpoints-a38.md` §1.2). The job row keeps one
`question`/`user_answer` pair that the next pause overwrites. Plan and review
decisions already have an idempotent approval ledger (ADR 0039); an answer does
not.

## Decision

An answer to a human checkpoint is a durable command bound to one immutable
checkpoint identity, recorded with attribution, applied at most once, and kept
distinct from an approval.

### D1. A checkpoint is a durable pause with a typed question and a derived identity

A checkpoint is `(job_id, step_id, question_hash)` where `question_hash` is the
canonical hash of the full typed `InputQuestion` (text, options, multi-select),
not only its text. `delegation_jobs.state = 'needs_input'` and
`lineages.state = 'needs_input'` are mirrors of that pause; the checkpoint
identity is the durable key that commands name. A new pause is a new checkpoint;
a previous one is never edited.

### D2. An answer is a durable command with a command id and attribution

Every answer carries a client-supplied or deterministically derived
`command_id` (from checkpoint identity and answer digest), an answer digest,
`answered_by`, `answered_at` and the surface (`cli`, `stdio`, `broker`, `tool`).
The answer text stays on the checkpoint row; the event journal records only the
checkpoint identity, `command_id`, digest, author and surface, never the answer
text. `answered_by` is the operating-system account the command runs as
(ADR 0032); Pandorx does not invent an application-level user directory.

### D3. Idempotency is enforced by the store, not by the caller

The answer update is a compare-and-set on the checkpoint identity:

- the same `command_id` for the same checkpoint returns the recorded outcome
  and never enqueues a second run;
- a different command for an answered or superseded checkpoint is a typed
  conflict and changes nothing;
- two concurrent commands have exactly one winner.

A retry is distinguishable from an obsolete checkpoint; today only the state
CAS separates them, and it reports both as "not respondable".

### D4. Resume is at most once and does not re-run sealed work

Answering resumes the paused Job in its worktree and continued session. A
retry of the answer does not enqueue a second run. Resume never repeats a sealed
Step, a decided plan revision or an applied approval. It may invoke the worker
role again: continuing the conversation is the work, not a repetition of it.

### D5. Answer and approval are different acts with different records

An **answer** resolves a question and continues the same Job
(`human_answer`). An **approval** decides one immutable proposal revision in
`refinement_approvals` and authorizes reviewer lenses or a correction
(ADR 0039). A free-text answer never approves, and an approval is never stored
as an answer. The review checkpoint resumes through the approval ledger and the
Job is resolved administratively; the input checkpoint resumes through the Job
queue.

### D6. Attribution is not authentication

`answered_by` attributes the command to the OS account and surface. Under one
account, Pandorx cannot distinguish applications (ADR 0032); it does not claim
to. The verified Unix peer UID may be recorded where the broker knows it, but it
is evidence of account, not of a person or an application.

### D7. Governance

No code closes GitHub issues. Epic #72 stays open until a human closes it. No
MCP surface is added by this contract.

## Consequences

- Additive workspace migration: checkpoint identity and answer command fields on
  `delegation_jobs`; existing paused Jobs remain answerable (identity derived on
  first answer).
- All answer surfaces share one application path and one transition actor; the
  child-batch path keeps its own `child_checkpoint` actor and decision ledger.
- The approval ledger is unchanged; approver identity remains an A35 debt.
- Retries become observable: accepted, replayed or obsolete.
- The TUI still has no worker-checkpoint surface; that is a separate unit.

## Alternatives considered

1. **A new checkpoint/answer table.** Rejected for now: the Job row already
   holds the pause, and the event journal already holds the audit; the identity
   fields are additive. Revisit if full Q/A history is required.
2. **State CAS alone as idempotency.** Rejected: a retry cannot tell "already
   answered" from "obsolete", and the answer is not bound to its question on
   every route.
3. **Treat an approval as an answer.** Rejected: different authority,
   projection and ledger (ADR 0039).
4. **Full user identity.** Rejected: no user model exists; the OS account is the
   documented trust boundary (ADR 0032).

## Sources

- `docs/architecture/human-checkpoints-a38.md`
- `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go`
- `internal/project/adapters/sqlite/delegate_child_decisions.go`
- `internal/pdd/domain/approval.go`; `internal/pdd/app/refinement/ledger.go`
- ADR 0032, 0033, 0039, 0040
