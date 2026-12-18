# ADR 0037: Worker Concurrency Pipeline Owns Job-State Ordering with One Writer, Bounded Stages and an errgroup Lifecycle

- **Status:** Proposed
- **Date:** 2026-12-17
- **Deciders:** Pandorx project owner
- **Work item:** `worker-concurrency-pipeline` (#14, WORKER-CONCURRENCY)
- **Related:** A30 contention evaluation (#56); A31.2 drain contract (#65); JOB-08 retries (#9); JOB-09 cancellation (#10); JOB-10 scheduling (#11); JOB-11 nested delegation (#12); JOB-12 per-attempt observability (#13); #161 execution timeout; ADR 0035 (derived delegation tree); ADR 0036 (journal as the event mechanism)

---

## Context

The worker is concurrent but unstructured. Each of N slot goroutines claims and runs a Job itself
(`internal/orchestration/app/workerpool/pool.go:107-167,230-264`); admission is a mutex
(`cmd/pandorx/worker_admission.go:35-91`); one heartbeat goroutine per running Job writes the lease
while the runner writes the same Job row (`cmd/pandorx/worker_cmd.go:350-358,382-475,845-891`);
claim housekeeping writes on every claim round (`internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:402-450,902-974`); and
`errgroup` is used nowhere. SQLite CAS, `lease_generation` and `BEGIN IMMEDIATE` already make each
transition single-winner across processes, and that authority must not be weakened. What is missing
is in-process ordering, explicit backpressure and a structured goroutine lifecycle. The audit is
`docs/architecture/worker-concurrency.md`; A30 showed claim p95 growing with concurrency without
returned busy errors, so this ADR does not claim a measured improvement.

Scope: one worker process. Other worker processes, the MCP server and the human CLI keep writing
the same database under the existing CAS rules; this ADR creates no cross-process coordinator.

## Decision

1. **One Job-state writer per worker process.** Every Job mutation originated by a worker
   (heartbeat, attempt start, terminal result, retry, pause, skip, cancellation confirmation,
   claimed-job expiry) goes through one `JobWriter` goroutine fed by a bounded queue. Each request
   carries its own result channel. The writer keeps per-Attempt ownership and a terminal latch in
   memory for ordering only; it never skips the SQL predicate `id + claimed_by + lease_generation +
   state + lease_expires_at` (and the attempt check). The writer is not a cross-process lock and
   does not serialize provider work or lineage writes.

2. **One precedence table.** The writer applies, in order: human cancellation (`cancelling` →
   confirm or reconcile, per JOB-09) > execution timeout (#161, only while not cancelling) > lease
   lost (persist nothing, publish no terminal event) > normal result (`done`, `failed`,
   `retry-scheduled`, `paused`, `skipped`). After a terminal latch no heartbeat or second terminal
   op reaches the database. This table is the single place where #161 and JOB-09 meet.

3. **Bounded stages with explicit backpressure.** One claimer feeds a jobs channel of capacity
   `concurrency` consumed by N executors. An admission token (slot + memory reservation) is
   acquired before the claim and transferred with the Job, so a claimed Job never waits on
   admission. The writer queue is bounded at `4 × concurrency` (one in-flight op per heartbeat and
   per terminal path). A full channel blocks the producer; a claimed Job is never dropped. Capacity
   saturation keeps the existing `ErrCapacitySaturated` polling, cancelable by context.

4. **`errgroup.WithContext` for the worker lifecycle.** The claimer, executors, writer and
   heartbeat supervisor belong to one group. Fatal errors (claim infrastructure, writer, listener)
   cancel the group. Runner errors are recorded and reported at the end (`ErrJobsFailed` for
   `--once`) and do **not** cancel sibling Jobs, preserving today's Drain semantics. `golang.org/x/sync`
   is already an indirect dependency (`go.mod:52`), so this promotes it to direct without a new module.

5. **Ordered shutdown.** Stop the claimer → account for the in-flight claim → close the jobs
   channel once empty → let executors finish during `--shutdown-grace` → on deadline cancel the run
   context → wait for executors, heartbeat goroutines and the writer → return a typed outcome →
   close the database. This preserves the A31.2 contract (`drained`, `deadline_exceeded`); it never
   reports a clean drain while an owned goroutine is live.

6. **Signal policy is explicit.** First SIGINT/SIGTERM starts the drain; a second one cancels
   active runs without `os.Exit` (cleanup still runs). `--once` keeps its current semantics and is
   documented as not draining on signal. Whether a hard second-signal policy is acceptable is the
   one point left for human confirmation.

7. **No scheduler, lease or Job-state change.** `ClaimScheduled` order, capacity policy,
   `lease_generation`, Job states, events, retries and cancellation semantics stay as they are.
   No new daemon or global writer. `--max-queued` remains a producer admission check (its
   check-then-enqueue race is noted, not fixed here).

## Consequences

Positive: one owner per in-process Job mutation; deterministic precedence; heartbeat/terminal
races become ordered instead of timing-dependent; shutdown has an explicit owner graph; the
existing CAS tests keep proving cross-process safety.

Negative: one more goroutine and queue per worker, with deadlock risk if the queue is undersized or
the writer blocks on SQLite; an extra hop of latency per write; the writer can become a bottleneck
under `busy_timeout` waits; and the design adds moving parts that must be covered by `-race`,
two-connection and leak tests before it replaces the current loop. The single writer does not reduce
SQLite contention from lineage writes or other processes.

## Alternatives considered

- **Keep per-goroutine writes with CAS** (current): correct across processes, but ordering and
  precedence stay scattered; rejected as the target for #14.
- **A mutex around repository calls**: serializes without ownership transfer, cannot bound a queue
  or prioritize heartbeats, and holds a lock across blocking DB I/O; rejected.
- **A global cross-process writer/daemon**: contradicts the SQLite authority and the no-new-daemon
  boundary of ADR 0035; rejected.
- **`errgroup` only, no writer**: simplifies the lifecycle but leaves multiple Job-state writers;
  acceptable as an intermediate WU, not as the whole decision.

## Non-goals

No change to the SQLite queue, no cross-process coordination, no reduction of payload memory, no
replacement of lease verification in SQL, no new Job state or event vocabulary, and no provider
execution serialization.
