# Versioned refinement: proposals, approvals and task revisions (A35.1/A35.2)

- **Status:** Audit proposal (no production code; the contract is proposed in [ADR 0039](../decisions/0039-versioned-refinement-approvals.md))
- **Date:** 2026-12-18
- **Observed base:** `origin/develop` at `ae1d6ab` (worktree `a35-refinement-audit`, branch `feat/a35-refinement-audit`)
- **Related epic:** [#69 - A35 Refinamiento versionado](https://github.com/yan2005dris-afk/pandorx-harness/issues/69)
- **Inputs:** [A33 audit](task-identity-a33.md), [ADR 0033](../decisions/0033-task-revision-and-authority.md), [A34 audit](task-persistence-a34.md), [A37.1 audit](chat-sessions-a37.md), ADR 0016, ADR 0030
- **Plan and evidence:** [`pdd/progress/versioned-refinement-a35.md`](../../pdd/progress/versioned-refinement-a35.md)

A35 asks that a dialogue produce a reviewable proposal, that an ordinary
comment approve nothing and start nothing, and that an explicit approval save
one revision without duplicating the approval on retry. "Refinement" is not an
existing domain term (`internal/project/app/knowledge` already calls a content
diff a `Refinement`, `service.go:57,276`), so this audit uses *proposal* and
*approval*. The closest mechanisms are the plan checkpoint, the review
checkpoint and the A34 task revision.

## 1. What already exists

### 1.1 Plan checkpoint: the proposal is versioned and decided explicitly

- A planner output is a sealed `StepRecord` with an output hash.
  `RecordPlanRevision` appends `PlanRevision{Revision, StepID, OutputHash,
  ProviderSessionID, Decision, Feedback, DecidedAt}`
  (`internal/orchestration/domain/lineage.go:181-211`); an optional early plan
  review is attached to it (`lineage.go:213-227`;
  `internal/orchestration/domain/plan_review.go:8-61`).
- `DecidePlan` accepts only the current revision and
  `approve|request_changes|reject`, and refuses a second decision on the same
  revision (`lineage.go:229-247`). `Transition` validates the state machine
  (`lineage.go:458-474`; `internal/shared/domain/state.go:70-109`).
- Resuming requires `awaiting_plan_approval`, the current `PlanRevision` and a
  checkpoint matching its sealed planner step
  (`internal/orchestration/app/run_flow/service.go:734-746`, `:1404-1425`,
  `:1469-1495`); `awaitPlanApproval` persists the gate (`service.go:1497-1525`).
- Decisions are explicit commands, never free text: `/planner
  approve|changes|reject` in the TUI
  (`internal/orchestration/adapters/tui/chat_commands.go:128-203`) or
  `pandorx run --plan-decision --plan-revision`
  (`internal/orchestration/adapters/cli/cli_run.go:206-209`). An ordinary
  message does not decide (`chat_commands.go:145-150`), matching
  `docs/pdd/README.md:158-167` and `docs/pdd/roles/orchestrator.md:47-52`.
- Sequential replay is guarded and tested
  (`internal/orchestration/app/run_flow/planner_checkpoint_test.go:98-108`).

### 1.2 Review checkpoint: explicit, but not versioned

- `RunDelegated` can pause in `awaiting_review_approval` and persist the
  lineage (`internal/orchestration/app/run_flow/run_delegated.go:446-461`);
  resuming requires that state and a decision (`run_delegated.go:240-247`,
  `:342-368`; `run_flow/service.go:747-751`, `:788-796`).
- Decisions are `approve|request_changes|reject`
  (`internal/orchestration/app/delegate/service.go:723-829`), exposed as
  `pandorx review approve|reject|request-changes <lineage_id>`
  (`cmd/pandorx/review_approval_cmd.go:18-130`).
- There is no revision counter, decision record or idempotency key.
  `ReviewFeedback` lives only in memory for the correction pass
  (`run_flow/types.go:81-86`; `run_flow/run_delegated.go:490-492`). The only
  replay test covers the happy path (`run_flow/review_checkpoint_test.go:80-132`).

### 1.3 Task revision: CAS exists, approvals do not

- The markdown living document carries `Revision: <n>` and is CAS-written under
  an exclusive lock (`internal/pdd/domain/revision.go:17-37`;
  `internal/pdd/app/pdd_doctor/adapters/git/revision_file.go:15-86`);
  `pandorx pdd move` requires `--expected-revision`
  (`cmd/pandorx/pdd_cmd.go:31-137`).
- The SQLite mirror has `tasks.revision` with a transactional CAS upsert
  (`internal/shared/platform/sqlite/schema_workspace.go:337-353`;
  `internal/pdd/adapters/sqlite/board_store_sqlite.go:68-126`), and subtask
  writes are guarded by the parent revision (`board_store_sqlite.go:230-306`).
- Import is markdown-first and atomic; export refuses a divergent `Status` and
  never creates a second document (`internal/pdd/app/board/board.go:120-161`,
  `:226-287`). `pdd doctor` reports invalid `Revision:` fields, R5
  (`internal/pdd/app/pdd_doctor/finding.go:8-15`).
- A34.2/A34.3/A34.4 are implemented (`pdd/progress/task-persistence-a34.md:128-149`).
  ADR 0033 is the contract: markdown is authoritative for `Status`, SQLite is a
  reconstructible mirror.
- The board's link columns `chat_session_id`, `lineage_id` and `review_verdict`
  exist (`schema_workspace.go:343-345`) and the store writes them when non-empty
  (`board_store_sqlite.go:96-118`), but no production caller sets them:
  `task create` exposes only slug, title, status and revision
  (`cmd/pandorx/task_cmd.go:32-77`), import leaves them empty
  (`board.go:144-153`), and nothing writes `review_verdict`.

### 1.4 Conversations: identity fields exist, the chat path drops them

- `ChatMessage` v2 carries optional `TaskID` and `LineageID`
  (`internal/chat/domain/chat.go:54-79`), but the TUI adapter maps only role,
  content and provenance (`cmd/pandorx/setup_chat.go:176-195`). The unwired
  `send_message` service is still the only writer of `TaskID`
  (`docs/architecture/chat-sessions-a37.md:134-158`).
- Formal-flow turns are not persisted in `chat_messages`; only conversational
  turns are (`internal/orchestration/adapters/tui/chat_conversation.go:146,191`).
- A pending plan is recovered by scanning every lineage and taking the latest
  `awaiting_plan_approval` one (`cmd/pandorx/setup_flow.go:121-150`;
  `chat_conversation.go:237`). It is not bound to its conversation or task, and
  `REQ-XX:` can start a second flow while one is pending
  (`chat_update.go:112-129`).

### 1.5 Idempotency precedents, and artifacts

- Delegation jobs have a client `idempotency_key` with a partial UNIQUE index
  and a canonical request hash (`schema_workspace.go:153,186`;
  `internal/project/app/delegate_jobs/request_hash.go:14-47`). Enqueue returns
  the stored job for the same key and payload and a typed
  `ErrIdempotencyConflict` otherwise
  (`internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:206-231`,
  `:275-312`; `internal/project/app/delegate_jobs/job_repository.go:47-49`).
- Child-batch approval is a CAS on the paused proposal
  (`internal/project/adapters/sqlite/delegate_child_decisions.go:18-44`), and
  the resume delivers the answer only to the matching
  `(step_id, question, state)` (`delegate_child_decisions.go:123-131`).
- Project memory has a `proposed -> approved` lifecycle
  (`internal/project/domain/decision.go:39-48`;
  `internal/project/app/knowledge/lifecycle.go:33-84`), but its store write is a
  blind `PutDecision`, not a CAS.
- `SaveArtifact` overwrites `pdd/active/<slug>/<stage>.md` without CAS
  (`internal/orchestration/adapters/artifacts/store.go:110-143`), while
  `SaveTask` never overwrites `pdd/tasks/<slug>.md` (`store.go:145-175`).
  `SaveLineage` materializes plan/apply/review artifacts at the end of a run
  (`internal/orchestration/app/report/service.go:130-199`;
  `internal/orchestration/adapters/cli/cli_run.go:794-810`). `pandorx review
  validate` checks the shape of `review.md`
  (`internal/pdd/domain/review.go:73-171`; `internal/pdd/adapters/cli/review.go:16-82`);
  it approves nothing.

## 2. Gaps

| ID | Gap | Evidence | Impact | Owner |
|---|---|---|---|---|
| G1 | The proposal is a mutable field inside the lineage payload: `PlanRevision.Decision` is edited in place | `lineage.go:229-247` | "Who approved what" depends on the last saved payload | A35.1 |
| G2 | No approval idempotency key or uniqueness at the proposal level | `lineage_store_sqlite.go:37-81`; `schema_workspace.go:8-17` | A retry cannot be told apart from a new approval | A35.1 |
| G3 | Lineage `Save` is a blind upsert with no CAS; two concurrent approvals can both pass the state check and both run the implementer or lenses | `lineage_store_sqlite.go:37-81`; `service.go:734-746`, `:1469-1495` | Duplicate provider work and lost steps (last payload wins) | A35.1 |
| G4 | The review checkpoint has no revision, decision record, persisted feedback or replay guard | `run_flow/service.go:209-241`; `delegate/service.go:723-829` | `request-changes` feedback is lost; approve can repeat | A35.1 |
| G5 | A pending proposal is global to the workspace, not bound to its conversation or task | `setup_flow.go:121-150`; `chat_update.go:112-129` | A plan from one dialogue can be approved in another; two pending plans collide | A35.1 |
| G6 | An approved proposal is never linked to the task: `lineage_id`, `review_verdict`, `chat_session_id` have no writer | `schema_workspace.go:343-345`; `board_store_sqlite.go:96-118`; `task_cmd.go:32-77` | The board cannot show which proposal approved which revision | A35.2 |
| G7 | No recovery between "approval saved" and "work started": the lineage is `implementing` with a recorded decision, and `Run` refuses to resume without a decision | `run_flow/service.go:682-687`, `:780-796` | An interrupted approval is orphaned | A35.2 |
| G8 | `pdd/tasks/<slug>.md` cannot be refined: `SaveTask` preserves the first version forever | `artifacts/store.go:145-175` | A refined spec has nowhere to persist | A35.1 (scope) |
| G9 | The plan artifact path `pdd/active/` is non-canonical under ADR 0030 and is overwritten without CAS | `artifacts/store.go:110-143`; ADR 0030 | The rendered proposal is not authoritative | A35.1 |
| G10 | Living documents use prose statuses (`approved (...)`, `completada ...`); import rejects them as disagreeing with the column | `pdd/progress/{controlled-job-cancellation-j09,events-questions-mock-u05,multiprovider-job-scheduling-j10,context-package-audit-a42}.md`; `board.go:130-140` | An approval written as prose is not machine-readable | A35.2 |
| G11 | Three counters are named revision/review: `Lineage.PlanRevisions`, `tasks.revision`/`Revision:`, `knowledge.Refinement` | `lineage.go:45-46`; `revision.go:17-37`; `knowledge/service.go:57` | Naming confusion when linking revisions | Document (A34 G13 rule) |
| G12 | No code closes GitHub issues | no `gh issue`/API call in the tree | Closing stays a human action | Already satisfied |

## 3. Disposition of the epic's candidate units

**A35.1 - Define proposal and approval of refinement: confirmed, narrowed.**
The proposal/explicit-approval behaviour already exists for the plan checkpoint
(1.1); A35.1 must not build a second proposal system. Its necessary scope is a
durable approval record with an idempotency key, a decision record for the
review checkpoint, and binding the pending proposal to its conversation and
task. G8 is decided: `pdd/tasks` stays human-authored (ADR 0033 D3) and the
versioned artifact is the living document.

**A35.2 - Link the approved proposal to the task review: confirmed, narrowed.**
Task revision CAS already exists (1.3); the missing piece is the projection:
one approval applies at most one task revision, writes the board link fields,
and a retry returns the stored result instead of incrementing again. G7 and G10
belong here.

**Split.** Five WUs of at most 600 lines each: approval ledger, checkpoint
integration, conversation binding, task-revision projection, and
visibility/doctor/docs.

## 4. What A35 must not duplicate

The revision/CAS contract of A33.2/A34.2/A34.3 (`revision.go`,
`board_store_sqlite.go`, `revision_file.go`, including `RevisionConflictError`);
the plan checkpoint (`PlanRevisions`, `DecidePlan`, `awaitPlanApproval`), which
is extended with the approval record instead of replaced; conversation
persistence (A37.1/`pandorx.chat/v2`), which gains the identity writer but no
second store; job idempotency (`delegation_jobs.idempotency_key`), whose pattern
(key + request hash + UNIQUE) is reused, not its table; and `pandorx review
validate`, which validates an artifact and approves nothing.

## Sources

- `internal/orchestration/{domain/lineage.go,app/run_flow,adapters/{sqlite/lineage_store_sqlite.go,tui/chat*.go,artifacts/store.go}}`; `internal/pdd/{domain,app/board,app/pdd_doctor,adapters/sqlite,adapters/cli}`; `cmd/pandorx/{pdd_cmd.go,task_cmd.go,review_approval_cmd.go,setup_flow.go,setup_chat.go}`
- `internal/project/{domain,app/delegate_jobs,app/knowledge,adapters/sqlite}`; `internal/shared/platform/sqlite/schema_workspace.go`; ADR 0033, ADR 0030, ADR 0016; `docs/pdd/README.md`; `docs/architecture/{task-identity-a33.md,task-persistence-a34.md,chat-sessions-a37.md}`
