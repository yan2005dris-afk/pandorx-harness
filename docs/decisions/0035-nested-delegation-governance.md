# ADR 0035: Nested Delegation Is One Derived Tree with a Typed Batch Ledger

- **Status:** Proposed
- **Date:** 2026-12-17
- **Deciders:** Pandorx project owner
- **Work item:** `nested-delegation-j11` (JOB-11, #12)
- **Related:** A17 nested-delegation audit (#43); JOB-08 (#9); JOB-09 controlled cancellation (#10); JOB-10 multi-provider scheduling (#11); ADR 0032 (OS account trust boundary); ADR 0033 (task revision and authority)

---

## Context

The JOB-11 audit (`docs/architecture/nested-delegation-j11.md`) reconstructed how child
delegations are represented and governed at `origin/develop` `e772652`:

- The parent-to-batch edge lives in `delegation_child_decisions(batch_id, parent_job_id,
  parent_step_id, decision, decided_at)` and the batch-to-child edge in
  `delegation_jobs.group_id = delegation_job_groups.id`. JOB-09 already reconstructs the whole
  tree from exactly these rows, with computed depth and cycle cutting, and cancels it
  (`internal/project/adapters/sqlite/delegate_job_cascade_repository_sqlite.go:92-110`;
  tests reach depth 2: `delegate_job_cascade_test.go:97-115,201-218`).
- `delegation_jobs` has no `parent_job_id`, `root_job_id` or `delegation_depth`
  (`internal/shared/platform/sqlite/schema_workspace.go:139-179`). Depth exists only transiently
  in the cascade query. `NativeFallbackRequest.Depth` is caller-declared and checked against zero
  (`internal/orchestration/domain/native_fallback.go:10`;
  `internal/orchestration/app/native_fallback/service.go:33-35`); A17 established it is not a
  security boundary (`pdd/review/audit-nested-delegation-a17.md:56,80`).
- Child dispatch passes only role, task, ticket, group and idempotency key
  (`cmd/pandorx/job_children.go:102-115`), so required capabilities, priority, attempts, skills
  and PR-review authorization are not inherited; the correction budget comes from the child's own
  ticket (`internal/orchestration/app/delegate/service.go:538-543`).
- Nothing bounds a proposal's unit count (`internal/project/domain/child_delegation.go:37-47`),
  the tree depth beyond the leaf-role rule (`:29,42`), or the total descendants.
- The native-vs-external mode is only in the proposal question text
  (`child_delegation.go:21,37`); the durable decision row does not store it, and native results are
  only embedded in the parent's `user_answer`
  (`internal/project/adapters/sqlite/delegate_child_decisions.go:38-45`;
  `cmd/pandorx/worker_cmd.go:619-620`).
- Per-batch results are overwritten by the next resume, and `agent_spans` has no job or group
  identity (`schema_workspace.go:310-331`), while `TraceEnv` is never propagated by production code
  (`internal/orchestration/app/trace/spans.go:70-86`).

This ADR fixes the durable model and the irreversible choices. It does not implement anything;
the work units are in `pdd/progress/nested-delegation-j11.md`.

## Decision

### 1. The delegation tree is derived, never duplicated

`delegation_child_decisions` (parent to batch) plus `delegation_jobs.group_id` /
`delegation_job_groups` (batch to child) remain the single source of truth for the execution tree.
`delegation_jobs` does **not** gain `parent_job_id`, `root_job_id` or `delegation_depth`.

Depth, ancestors and descendants are computed by recursive queries, using the indexes that already
exist (`UNIQUE(parent_job_id, parent_step_id)` and `idx_delegation_jobs_group_seq`,
`schema_workspace.go:187,215`). A Job's depth is the number of batch edges above it; the root
orchestrator is depth 0.

Reasons:

- The same edge already supports cancellation, waiting and authorization; a second copy on the Job
  row would have to be kept in sync by every dispatch path and could drift.
- A `parent_job_id` on `delegation_jobs` cannot describe native units, which have no Job row. The
  tree model must work for both, and only the batch ledger does.
- `root_job_id` is the root of the ancestor chain and `delegation_depth` is `COUNT(ancestors)`;
  both are cheap to derive and expensive to keep correct.
- A17's approved plan explicitly excluded a depth column
  (`pdd/tasks/audit-nested-delegation-a17.md:9`), and nothing in JOB-11's evidence justifies
  reversing that.

What is added instead is a documented, reusable tree query (ancestors, descendants, depth) and a
`pandorx job tree` view. `agent_spans` is not the tree: it is a host-written provider trace with no
job identity. If a host records native spans, it should carry `pandorx.parent_job_id`,
`pandorx.batch_id` and `pandorx.unit` in `attributes_json` (`schema_workspace.go:324`), which is a
convention, not a schema change. Lineages stay execution records; they get no parent link.

### 2. The child-batch decision row is the batch ledger

`delegation_child_decisions` is extended with:

| Column | Type | Meaning |
|---|---|---|
| `mode` | `TEXT NOT NULL DEFAULT 'pandorx' CHECK (mode IN ('pandorx','native'))` | Typed origin of the batch, taken from the validated proposal |
| `results_json` | `TEXT` | Sealed, bounded, sanitized outcome of the batch |

`delegation_jobs` is extended with:

| Column | Type | Meaning |
|---|---|---|
| `budget_lines` | `INTEGER NOT NULL DEFAULT 0` | Effective correction-budget cap resolved at enqueue (0 = no cap) |

`results_json` is one versioned object for both modes:

```json
{"schema":"pandorx.child_batch_results/v1","outcome":"completed",
 "units":[{"ticket":"slug","role":"implementer","mode":"pandorx",
           "job_id":"job-...","lineage_id":"...","state":"done","output":"..."}]}
```

- `outcome` is `completed`, `rejected`, `cancelled`, `host_owned` or `abandoned`.
- External units are a sealed snapshot of the group at resume time; the Job rows remain
  authoritative for live state.
- Native units are the host report grouped by the proposal's tickets and validated against it
  (exactly the proposed tickets, no repeats, non-empty ID, allowed state). `agent_id` is kept when
  the host provides it.
- The payload is bounded and sanitized like other durable text; it never stores prompts or secrets.

Reasons:

- One row already exists per batch, for both modes; extending it avoids a second identity.
- A per-unit table would duplicate the external Job identity and add a repository for a few host
  fields. The JSON keeps the audit complete without a new aggregate. If per-unit SQL queries become
  necessary, a normalized table can be added later as an additive change.
- Without this, the mode is lost when the question is replaced and results are lost at the next
  resume; no other durable structure holds them.
- `budget_lines` makes the inherited cap survive restarts and enter the request fingerprint; the
  ticket file can change after enqueue, so recomputing it at run time would not be the same request.

### 3. Limits are shared configuration with conservative defaults

A `delegation` section is added to the shared governance configuration, resolved workspace over
machine over defaults and logged with a fingerprint like `scheduling`
(`internal/governance/domain/scheduling.go:204-222`):

| Key | Default | Meaning |
|---|---|---|
| `max_depth` | `1` | Maximum batch edges below the root; 1 preserves today's leaf behavior |
| `max_children_per_job` | `8` | Units in one approved proposal |
| `max_descendants_total` | `16` | Whole subtree below one Job across all its batches |

Semantics: `0` or absent means "use the default"; a positive value is the cap; negatives are
invalid. There is no "unlimited": raising a limit means setting a larger positive value. Raising
`max_depth` above 1 does not by itself enable nested proposals, because the leaf-role rule (A17)
still applies; it only makes the data limit explicit.

Enforcement happens before any mutation, at every entrypoint that can dispatch a batch or accept a
native unit (`pandorx job children`, native fallback). A proposal over the limit is rejected; the
parent can then be resumed with a rejection message. The proposal stored at pause time is a
request, not an authorization, so pausing is not rejected; approving is.

Reasons for the numbers: observed proposals in the repository are one unit (tests) and the
orchestrator prompt shows one unit, so 8 leaves ample headroom; 16 descendants is twice a full
batch and bounds a subtree even if depth is raised later. A project that legitimately needs more
raises the configuration with an explicit value.

### 4. Inheritance is restrictive by construction

When a batch is dispatched, each child request is derived from the parent Job, never from defaults
alone:

| Field | Rule | Why |
|---|---|---|
| `Skills` | Subset of the parent's | More skills is more capability |
| `RequiredCapabilities` | Superset of the parent's | More requirements is stricter |
| `Priority` | `<= parent.Priority` | A child must not outrank its parent |
| `MaxAttempts` | `<= parent's effective` | A child must not retry more |
| `RequireReviewApproval` | At least as strict as the parent | A child must not downgrade review |
| `AuthorizePRReview` | Never inherited; explicitly `false` | PR review is a group-level human authorization |
| `budget_lines` | `min(parent cap, child ticket cap)`, with 0 = no cap | A child never exceeds the parent |

The delegation authorization itself is re-evaluated from the shared policy at execution
(`internal/orchestration/app/delegate/service.go:200-206`), not copied as a value.

Token and cost budgets are **not** inherited or enforced here: JOB-10 deferred them to #13
(`pdd/progress/multiprovider-job-scheduling-j10.md:26`). A shared correction-budget pool is also
deferred until per-attempt measurement exists; the per-child cap is the enforceable part today.

### 5. Acyclicity is a data invariant

The graph parent to batch to child must stay acyclic. `batch_id` is content-addressed
(`child_delegation.go:48`), which prevents cycles in normal use, and the repository now also
enforces the invariant: a decision whose `batch_id` is an ancestor of its `parent_job_id` is
rejected before insertion. The cascade query keeps its `UNION` plus depth bound as the last line of
defense for already-corrupted data (`delegate_job_cascade_repository_sqlite.go:94-110`).

No foreign keys are added: SQLite cannot add them to existing tables without rebuilding, native
batches have no group row, and `delegate --group` intentionally allows any group
(`cmd/pandorx/delegate_cmd.go:140`). Group membership is documented as the child relation and
validated by the tree query.

### 6. Deadlock freedom comes from releasing, not reserving

- No per-tree or per-batch slot reservation is introduced. Workers remain a shared pool governed
  by JOB-10 capacity.
- The invariant "a Job that waits for descendants holds no lease" stays mandatory: the parent is in
  `needs_input` with `claimed_by` and `lease_expires_at` cleared
  (`delegate_job_repository_sqlite.go:1167-1178`). A future nested flow must preserve it.
- Batch dispatch is admission-preflighted, so a batch is not started when the queue cannot accept
  all its units; the check is advisory, and a partial batch remains repairable by repeating
  `--approve` because dispatch is keyed and idempotent.
- A batch that cannot complete can be abandoned: dispatched children are cancelled through JOB-09
  and the parent is resumed only when they are terminal, with an explicit message. This removes the
  "parent blocked forever" case without a coordinator.

### 7. Cascade cancellation reuses JOB-09 and seals the ledger

Cancelling a parent reuses `RequestCascadeCancellation` unchanged for external children and paused
parents. After a complete cascade, every open batch of a cancelled member is sealed in the ledger:

- External batch: `outcome: cancelled`, units from their final Job states.
- Native batch: `outcome: host_owned`, no invented per-unit state. Pandorx cannot stop a host-native
  subagent and says so.

Sealing is idempotent and runs only after the cascade reaches its fixed point, so a partial
cascade leaves the ledger open for a retry.

### 8. No new coordinator

Recovery is idempotent commands plus visible state: `approve`/`resume` repair dispatch, `job tree`
shows what is missing, `--abandon` closes a stuck batch, and stale native reservations are
reconciled explicitly. A background watcher that resumes parents automatically is out of scope;
the host or a human remains the coordinator.

## Consequences

- The tree has one representation, valid for external and native units, with no duplicated columns
  to drift.
- Depth and descendant counts are computed per operation; acceptable for the bounded defaults and
  backed by existing indexes, but a very large database will pay a recursive query.
- Every batch, external or native, has a durable mode and sealed outcome; `job tree` can render it.
- Nested proposals stay limited to one level by role until A17's leaf policy is changed; the
  configured depth is a data limit, not an enablement.
- A child can no longer silently gain capabilities or priority that its parent lacked, at the cost
  of some legitimate cases that must be declared by the parent.
- `budget_lines` is one more Job column and a request-fingerprint version bump.
- Native units can be reported and cancelled in the ledger but still cannot be stopped by Pandorx;
  the host owns them.
- The parent is still resumed by the host or a human, not automatically.

## Alternatives Considered

1. **Add `parent_job_id`, `root_job_id` and `delegation_depth` to `delegation_jobs`.** Rejected: it
   duplicates the decision edge, cannot represent native units, needs backfill and synchronization,
   and the existing reconstruction already works and is tested.
2. **A new `delegation_native_units` table with one row per native unit.** Rejected for v1: it
   duplicates the batch identity and adds a full aggregate for a handful of host fields; the typed
   ledger JSON covers traceability. Revisit only if per-unit queries are required.
3. **Store the mode on `delegation_job_groups`.** Rejected: native batches have no group row, and
   the group is the external child container, not the batch record.
4. **Unlimited defaults and opt-in limits.** Rejected: the failure mode (runaway fan-out or depth)
   is destructive and silent; conservative defaults with explicit raising is the fail-safe choice.
5. **Reserve worker slots for a batch so its children always run.** Rejected: it creates the
   deadlock it tries to prevent when several trees reserve at once; releasing the parent's slot is
   the correct invariant.
6. **Inherit everything from the parent verbatim.** Rejected: it would propagate a permissive
   PR-review authorization or a high priority into children; restrictive intersection is the safe
   default.
7. **Wait for token/cost metering before any budget decision.** Rejected: the correction-budget cap
   can be inherited now; token budgets stay with #13.
8. **A background coordinator that resumes parents when a batch finishes.** Rejected for now: it
   adds a daemon and a second owner of Job state; idempotent commands and visible state cover
   recovery, and the host already coordinates the batch.

## Sources

- `docs/architecture/nested-delegation-j11.md` (JOB-11 audit).
- `pdd/review/audit-nested-delegation-a17.md` (A17 leaf guard, slot release, declared depth).
- Code references cited inline at `origin/develop` `e772652`.
- Issues #12, #43, #10, #11, #9.
