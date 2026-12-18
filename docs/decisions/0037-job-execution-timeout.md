# ADR 0037: Execution Timeout Is a Per-Attempt Worker Deadline, Not Administrative Expiry

- **Status:** Proposed
- **Date:** 2026-12-17
- **Deciders:** Pandorx project owner
- **Work item:** `job-execution-timeout` (JOB-08-R1, #161)
- **Related:** JOB-08 retry and recovery (#9); JOB-09 controlled cancellation (#10); A14 minimal
  recovery policy (#40); `job-expire-governance` (administrative expiry of queued jobs); ADR 0036
  (per-attempt observability, JOB-12); audit `docs/architecture/job-execution-timeout.md`

---

## Context

The audit at `origin/develop` `e7807ad` (`docs/architecture/job-execution-timeout.md`) established:

- No execution timeout exists today, neither per Job nor per Attempt. `DelegateJob` has no such
  field (`internal/project/domain/delegate_job.go:32-165`), the workspace schema has no column
  (`internal/shared/platform/sqlite/schema_workspace.go:139-180`), and the worker derives its
  execution context with `context.WithCancelCause`, not a deadline
  (`cmd/pandorx/worker_cmd.go:349-359`). JOB-08's review had already deferred it
  (`pdd/review/job-retry-recovery-a09.md:101,105`).
- The lease detects a dead worker, not a hung execution. The heartbeat runs in its own goroutine
  and keeps renewing the lease while the worker process lives
  (`cmd/pandorx/worker_cmd.go:345-358,842-891`;
  `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:1267-1302`), so a provider
  that never returns leaves the Job `running` indefinitely with a healthy lease.
- Expiry cannot stop that Job. Administrative `Expire` is restricted to `queued → expired`
  (`delegate_job_repository_sqlite.go:959-977`), and `ExpireClaimed` requires the worker's live
  lease (`:944-957`). Queue TTL is explicitly independent of execution timeout
  (`pdd/tasks/delegation-hardening-p0.md:44`).
- Cancellation (JOB-09) can stop it, but only after a human asks: `running → cancelling`, heartbeat
  returns `ErrCancellationRequested` (`:1296-1298`), the managed process tree is terminated by
  `cliexec` (`internal/orchestration/adapters/providers/cliexec/cliexec.go:101-117`;
  `command_unix.go:12-27`), and the stop is confirmed or explicitly reconciled (`:1438-1464,1490-1559`).
- Retry safety is already fail-closed: only a typed transient failure proven before any external
  effect is retried (`cliexec.go:208-213`; `worker_cmd.go:418-430`). A post-start or ambiguous
  failure is terminal, and an expired lease is `failed/lease_expired_indeterminate`
  (`delegate_job_repository_sqlite.go:897-942`). The typed recovery cause
  `DelegateRecoveryCauseTimeoutIndeterminate` exists but is unused in production
  (`internal/project/domain/delegate_recovery_policy.go:30,68-73`).

The open question is therefore how to bound one execution without breaking the established retry,
lease and cancellation semantics. The choices below are durable (a stored field, terminal result
codes and event causes), so they are recorded before implementation. Implementation is split into
work units in `pdd/progress/job-execution-timeout.md`.

## Decision

### 1. The budget is per Attempt, configured per Job

`execution_timeout` is a Job-level option applied independently to each Attempt: it is measured from
the claim that started the Attempt (`delegation_jobs.started_at`) to that Attempt's terminal
transition. Queue wait, retry backoff and human pauses (`needs_input`,
`awaiting_review_approval`) do not consume it. Every retry gets a fresh budget, still bounded by
`max_attempts`; no separate job-wide deadline is added now.

Reasons:

- The issue asks to bound "el tiempo total de ejecución de un intento" while configuring the value
  per Job (`#161`).
- A job-wide deadline would charge retry backoff to the next Attempt and could kill an Attempt that
  had just started after waiting, making the retry policy useless.
- Human review can take days; it must not consume an execution budget.
- A future aggregate cap can be added as a separate field without reinterpreting this one.

### 2. Expiry cancels the Attempt; it does not own a Job transition

When the deadline fires, the worker cancels the execution context with a typed cause, stops its
heartbeat, and terminates the managed process tree through the same `cliexec` path JOB-09 uses. It is
not `Expire`/`ExpireClaimed`, not queue TTL and not lease expiry.

The durable lease and its generation remain the only authority to write the outcome: the worker
persists the result under its lease CAS, and a lost lease wins over the timeout. If the lease is
already gone, no timeout event is published. A timeout never marks a Job `done`, and every terminal
or pause write after execution is gated on the deadline not having fired.

Reasons:

- `Expire` cannot represent a running Job whose process may still exist, and it has no lease.
- Reusing lease expiry would label a live-worker timeout as `lease_expired_indeterminate`, losing
  the cause and conflating two detections.
- The cancellation machinery already terminates the process tree and reconciles an unconfirmed
  stop; the timeout is a new trigger for it, not a new lifecycle.

### 3. The outcome is fail-closed and typed

- If the provider was **never invoked** (proven by an invocation marker set before the first call,
  not by the post-return effect tracker), the existing retry policy applies with a
  timeout-before-effect cause. The Attempt ends `failed` with result code `execution_timeout` and
  the Job may be requeued.
- If the provider **was invoked, or that cannot be proven**, the Job ends
  `failed/execution_timeout_indeterminate`, the Attempt ends `failed`, and there is no automatic
  retry or reclaim.
- No new `delegation_attempts.state` value is added: the existing `failed` state plus typed result
  codes carries the outcome, avoiding a CHECK-constraint migration.
- A pending human cancellation keeps precedence: a timeout must not turn a `cancelling` Job into a
  timeout failure behind the human's back.

Reasons:

- The current effect tracker marks "effect started" only after the provider returns
  (`worker_cmd.go:734-749`), so it cannot classify a hung call. A marker set before invocation is
  pessimistic and safe.
- Never retrying an ambiguous timeout preserves "no duplicated external effects" (A14, JOB-08).
- Never reporting `done` after the deadline preserves the invariant that completion means the work
  finished.

### 4. The option is durable, fingerprinted and resolved conservatively

- `delegation_jobs` gains `execution_timeout_ms INTEGER NOT NULL DEFAULT 0` (0 disables). Existing
  rows keep 0; no timeout is invented for them.
- The default for new Jobs is **60 minutes per Attempt**, overridable per Job and disableable with
  0. Negative values are invalid; a positive value has a documented maximum.
- The value is part of the canonical request fingerprint (version bump), so two requests differing
  only in timeout are not deduplicated as the same request.
- Child Jobs inherit restrictively: a child never gets a timeout larger than its parent's effective
  timeout; if it does not request one, it inherits the parent's.
- A live heartbeat never extends the deadline; a dead heartbeat keeps the existing
  `lease_expired_indeterminate` outcome.

The 60-minute default is conservative relative to the existing surfaces: the lease defaults to 30
minutes (renewed), `job wait` to 15 minutes, and the longest historical Job observed in this
workspace's job database was about 18 minutes. It leaves headroom for XL implementation work while
still bounding a true hang. It is a policy default, not a measured optimum; 0 disables it.

## Consequences

Positive:

- A hung provider with a live worker becomes bounded and produces a typed, non-retryable outcome.
- The heartbeat stops at the deadline, so lease expiry becomes a second safety net if the provider
  ignores the context.
- Pre-effect timeouts remain retryable, preserving the existing recovery policy.
- `status`, `job wait` and `wait_task` can report the configured budget and the indeterminate result.

Negative:

- A provider that ignores context still holds its worker slot until it returns; the Job can be
  finalized by lease expiry, but the slot is not freed.
- A 60-minute default may cut very long legitimate executions; operators can raise it or disable it.
- `job wait` and `wait_task` defaults (15 minutes) are shorter than the execution default; callers
  waiting on long Jobs must extend their own wait timeout.
- The minimal race between checking the cause and the terminal CAS remains; closing it would need a
  persisted deadline predicate in the CAS.

## Alternatives considered

- **Job-wide deadline across Attempts.** Rejected for now: it charges backoff and cannot tell which
  Attempt was cut. It can be a separate aggregate cap later.
- **Reuse administrative expiry.** Rejected: it only accepts queued Jobs, has no lease, does not stop
  a process and would report `expired` without proving the stop.
- **Rely only on lease expiry.** Rejected: it requires the worker to die or lose its heartbeat; it
  never fires for a hung provider with a healthy worker.
- **Only stop waiting (client-side).** Rejected: the process would keep consuming resources and
  could still produce external effects.
- **Only provider-level timeouts.** Rejected as the Job guarantee: they are per invocation,
  optional (CLI adapters are built with zero timeout,
  `internal/orchestration/adapters/cli/cli_run.go:631,646-690`), and do not cover an Attempt with
  several invocations.
