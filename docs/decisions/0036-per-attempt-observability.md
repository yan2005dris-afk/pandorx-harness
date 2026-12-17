# ADR 0036: Per-Attempt Observability Is a Projection of the Existing Journal and Sealed Steps

- **Status:** Proposed
- **Date:** 2026-12-17
- **Deciders:** Pandorx project owner
- **Work item:** `job-observability-j12` (JOB-12, #13)
- **Related:** JOB-08 retries (#9); JOB-09 controlled cancellation (#10); JOB-10 multi-provider scheduling (#11); JOB-11 nested delegation (#12); ADR 0035 (derived delegation tree); ADR 0032 (OS account trust boundary); A12/A13 attempt identity (`pdd/progress/audit-job-attempt-lineage-a12.md`, `persist-job-attempt-identity-a13.md`)

---

## Context

The JOB-12 audit (`docs/architecture/job-observability-j12.md`) inventoried, at `origin/develop` `9b6eb28`, what can answer "what happened during a Job and each attempt":

- `delegation_group_events` is already an append-only journal with `kind`, `cause_code`, `from_state`/`state`, `job_id`, `group_id`, `lease_generation`, `lineage_id`, `actor` and a bounded `detail` (`internal/shared/platform/sqlite/schema_workspace.go:227-247`; `internal/project/adapters/sqlite/delegate_job_events_sqlite.go:18-38`).
- `delegation_attempts` already stores one row per accepted claim with `attempt_number = lease_generation`, `claimed_at`, `started_at`, `finished_at`, `provider`, `model`, `state`, `result_code`, `error_code`, `lineage_id` and `step_id` (`schema_workspace.go:190-208`; `internal/project/domain/delegate_attempt.go:25-43`).
- Sealed `StepRecord`s already carry provider, model, tokens, cost, duration and measured flags, plus failed attempts and fallback decisions (`internal/orchestration/domain/receipt.go:87-124`).
- `pandorx telemetry` already aggregates step records by provider, role and lens with measured counts and an OTLP/HTTP JSON export (`internal/orchestration/app/telemetry/service.go:14-41,53-133`; `internal/orchestration/app/telemetry/otlp.go:60-140`).
- Nothing exposes attempts in the CLI, `job events` hides `detail` in text, there is no `job stats`, no retention, and `agent_spans` has no Job identity (`docs/architecture/job-observability-j12.md` §9).

The issue proposes a dot-named event namespace, a metric list and grouping dimensions. The risk is building a second observability mechanism next to the journal that already exists. This ADR fixes the irreversible choices; the work units are in `pdd/progress/job-observability-j12.md`.

## Decision

### 1. There is one event mechanism: the existing journal

Job and group lifecycle stays in `delegation_group_events` with `kind` + `cause_code` + `detail`. The dot-named events proposed by the issue (`job.enqueued`, `attempt.*`, `lease.*`, `provider.fallback`, …) are a vocabulary mapped onto existing causes, not a new table, stream or namespace. A cause that is genuinely missing is added to the existing catalogue (`internal/project/domain/delegate_group.go:9-41`) with a cause code, never as a parallel event system.

Reasons: the journal already carries every lifecycle transition with actor, cause, generation and lineage; a second mechanism would split the audit trail and force consumers to read two sources. The full mapping is in the audit §4.

### 2. The attempt identity is `delegation_attempts.id` joined by `(job_id, lease_generation)`

`delegation_attempts.id` (`da_…`) is the canonical identity of one accepted claim. The durable, reconstructable key is `(job_id, lease_generation)` because `attempt_number = lease_generation` and the table declares `UNIQUE (job_id, lease_generation)` (`schema_workspace.go:190-208`; `delegate_job_repository_sqlite.go:639-659`). Events already carry both `job_id` and `lease_generation`, and steps correlate through `lineage_id`/`step_id`; therefore **no `attempt_id` column is added to the journal**.

`provider` and `model` are attributes of an attempt *when known*: they are written when the attempt closes (`delegate_job_events_sqlite.go:78-98`) and remain NULL for attempts whose lease expired (`delegate_job_repository_sqlite.go:929-934`). The Job's `provider`/`model` are the requested identity, not the effective runtime after a fallback; the effective runtime is the sealed step's provider/model. Reports must show "unknown", not the requested provider, when the attempt's effective provider is not recorded.

Reasons: reusing `lease_generation` keeps the journal unchanged and matches the fencing token operators already use; adding a second identifier to events would create two sources of truth for the same attempt.

### 3. Metrics are derived, not stored; a future gap gets an additive v17 migration

`job stats` is a read-only projection over `delegation_jobs`, `delegation_attempts`, `delegation_group_events`, `delegation_child_decisions`/`delegation_job_groups` and `step_records`. There is no metrics table, no counter column and no migration in JOB-12; the workspace schema stays at v16 (`internal/shared/platform/sqlite/engine.go:24`).

If a later unit proves a value cannot be derived, it adds columns or tables in an **additive** migration to the next free version (v17, since v16 is taken by the JOB-11 child-batch ledger), idempotent, with no invented backfill, and with the "unknown is not zero" defaults: NULL means unknown, never a fabricated zero.

Reasons: all metrics in the issue except heartbeat failures and true lease recovery are already derivable (audit §2, §10); storing them would duplicate data that is already sealed and could drift.

### 4. Tokens and cost follow the measured flags; per-attempt attribution is explicit about ambiguity

Tokens and cost come only from sealed `StepRecord`s (`TokensIn`, `TokensOut`, `CostUSD` with `TokensInMeasured`, `TokensOutMeasured`, `CostMeasured`). A value counts only when it is measured; a missing measurement is reported as unknown, never as zero. This reuses the rule already implemented in telemetry (`internal/orchestration/app/telemetry/service.go:135-171`).

Per-attempt attribution: a step record belongs to the attempt whose `[started_at, finished_at]` window contains its `sealed_at`, or to the attempt named by `attempt.step_id` when that matches. If two attempt windows overlap (a lease expired while the old worker was still running) or the timestamps are missing, the affected usage is reported as ambiguous/unknown, not split or double-counted. Job-level totals always come from the lineage and are unaffected by the per-attempt split.

Reasons: providers report usage per call, and the harness aggregates it per step; failed calls inside a step do not produce a step record, so no scheme can recover their usage. A time-window rule is the only one that needs no migration, and marking ambiguity protects the "unknown, not zero" invariant.

### 5. Aggregation is a CLI command; OpenTelemetry reuses the existing export

Aggregation lives in `internal/project/app/delegate_jobs` (pure read model) plus a SQLite adapter, exposed as `pandorx job stats <job_id>` with `--json` and optional grouping. Attempt history is exposed with `pandorx job attempts <job_id>` over the already existing `ListAttempts` (`delegate_job_repository_sqlite.go:1057-1093`; `internal/project/app/delegate_jobs/service.go:140-147`), and `job events` prints the already persisted `detail`. There is no new daemon, service, metrics endpoint or TUI in JOB-12.

OTel-ready output means the existing `telemetry --format=otlp <lineage-id>` (`internal/orchestration/app/telemetry/otlp.go:60-140`), extended only with job/attempt attributes if a trace already exists. Spans are never invented from events.

Reasons: the CLI is the product surface used today; a service would contradict "sin crear un segundo mecanismo de observabilidad".

### 6. Sanitization is by construction; retention is explicit and manual

Metrics and event detail carry only numbers, durations and sanitized codes. No prompt, output, error text or secret is copied from `delegation_jobs.output`, `step_records.payload` or provider messages into metrics or events. The existing sanitizers stay (`delegate_job_events_sqlite.go:108-120`; `delegate_retry_after.go:61-71`; `internal/project/app/delegate_jobs/cancel_reason.go:16-60`), and span `attributes_json` is sanitized like `input_text`/`output_text` (`internal/orchestration/app/trace/spans.go:122-156`).

Retention is a deliberate human action, never automatic: a prune command requires an explicit cutoff and a dry run before applying, deletes only terminal records older than the cutoff, never touches Jobs in `queued`/`running`/`needs_input`/`awaiting_review_approval`/`cancelling`, group rows or Jobs referenced as a parent in `delegation_child_decisions` (the batch ledger is the tree's source of truth, ADR 0035), and keeps sealed batch results. It removes journal rows and attempts (and separately spans) only; content fields (`output`, `question`, `user_answer`, step payloads) are not rewritten by the prune.

Reasons: the journal is audit evidence; silent retention could destroy the only record of a provider failure or a human decision. Bounded, explicit deletion satisfies the issue without inventing a policy nobody approved.

### 7. Token and cost budgets are split: measurement here, enforcement in a follow-up

JOB-12 measures and reports tokens/cost where the adapter reports them. Enforcement of a token/cost budget (hard stop, per-provider window, warning) is **not** implemented in JOB-12; it is a follow-up unit because:

- usage is unknown for failed calls, so an enforcement rule would have to define what happens when the metric is unknown (it must never block on unknown);
- JOB-10 left budgets "subject to human approval" (`pdd/progress/multiprovider-job-scheduling-j10.md` §3 S9) and JOB-11 deferred them explicitly (`pdd/progress/nested-delegation-j11.md` §1);
- the correction budget (`budget_lines`) already exists and is a different budget, not a token budget (`internal/project/domain/delegate_job.go:54-56`).

JOB-12 delivers the measured data a budget would need and documents the unknown semantics; the enforcement policy needs its own approved decision.

Reasons: measuring is observability; blocking is policy. Splitting keeps this issue P2 and prevents a budget from silently stopping work on an unmeasured provider.

## Consequences

- No schema migration: the workspace stays at v16 and existing databases keep working.
- `job stats`, `job attempts` and the `job events` detail are computed on read; their cost is bounded by the existing indexes (`idx_delegation_group_events_job_cursor`, `idx_delegation_jobs_state_priority_seq`) and by per-Job queries.
- `lease_recovery_count` and `heartbeat_failures` are reported as unknown (with the `lease_expired_indeterminate` proxy named separately) until a unit persists them.
- Per-attempt token/cost can be unknown for multi-step attempts with overlapping windows; Job totals remain complete as measured.
- The dot-named event vocabulary is documentation/CLI sugar; the journal remains cause-coded.
- Budget enforcement remains open and must be decided separately.

## Alternatives Considered

**A second event stream with dot-named events.** Rejected: it duplicates the journal, splits consumers and adds a writer to every transition.

**Store metrics in new columns on `delegation_attempts` (tokens, cost, durations).** Rejected for JOB-12: the step records already own the measured values; copying them risks divergence and needs a migration. It can be revisited if per-attempt attribution proves impossible.

**Attribute step records to attempts with a new `attempt_id` column.** Deferred: it is an additive v17 change that only pays off for multi-step attempts; the time-window rule with ambiguity marking covers JOB-12 without migration.

**Use `agent_spans` as the observability substrate.** Rejected: no Job/attempt identity, no production writer and `TraceEnv` is unused (`spans.go:70-86`); ADR 0035 already rejected it as the delegation tree.

**Automatic retention with a default period.** Rejected: the journal is audit evidence and there is no approved retention period; explicit cutoff plus dry-run keeps deletion deliberate.

**Implement token/cost budgets here.** Rejected for JOB-12: enforcement on unknown usage is a policy decision, and the issue is observability; the measurement foundation is delivered instead.

## Sources

- `docs/architecture/job-observability-j12.md` (this audit)
- `pdd/progress/job-observability-j12.md` (work units)
- `internal/shared/platform/sqlite/schema_workspace.go`
- `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go`
- `internal/project/adapters/sqlite/delegate_job_events_sqlite.go`
- `internal/project/domain/{delegate_group,delegate_attempt,delegate_job,delegate_retry_after,child_batch}.go`
- `internal/orchestration/domain/receipt.go`
- `internal/orchestration/app/telemetry/{service,otlp}.go`
- `cmd/pandorx/{job_cmd,job_events,telemetry_cmd,trace_cmd}.go`
- `docs/decisions/0035-nested-delegation-governance.md`
