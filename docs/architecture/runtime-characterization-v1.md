# Runtime characterization: workers and delegation

Version: 1.0
Observed base: `develop` at `04b72a0c2be534887e0f991878d60c7d77e4ec15`
Characterization: issue [#27](https://github.com/yan2005dris-afk/pandorx-harness/issues/27)
Plan reference (workspace sibling): `../docs/pandorx-plan-maestro.md` (Pandorx Plan Maestro v3.0)

This document records the implementation visible at the stated base. “Present” means code exists in that tree; “tested” means a named test covers the behavior; neither label claims that every test in the repository was run. The architecture in the Plan Maestro is a target, not evidence that the target components already exist.

## Runtime path

```text
CLI: pandorx delegate [--background] / external caller
  -> orchestration/app/delegate.Service.Execute
       -> authorize + reconcile request
       -> optional native overflow when saturated and host/policy allow
       -> catalog resolution + enqueue in SQLite
  -> CLI: pandorx worker [--once] [--concurrency N]
       -> memory admission gate -> SQLite claim (CAS + lease generation)
       -> executeJob -> authorization/preflight -> worktree -> delegate/run_flow
       -> heartbeat in parallel; loss/error cancels execution
       -> verify lease -> optional Git checkpoint -> pause or terminal write
       -> durable job-state event in the same SQLite transaction
```

The request path and execution path are separate processes when the worker is detached. SQLite is the authority for queue state and leases. The host-native subagent selected by overflow runs outside the worker process and reports its fallback outcome through the native-fallback command.

## Entry points, responsibilities, and consumers

| Concern | Entry point / implementation | Current behavior and consumers |
|---|---|---|
| CLI composition | `cmd/pandorx/main.go:newRootCmd` | Registers `delegate`, `worker`, `job`, `status`, `delegation` and other commands. The root command does not register an `mcp` server command. |
| Submit delegation | `cmd/pandorx/delegate_cmd.go:newDelegateCmd`; `internal/orchestration/app/delegate/service.go:Service.Execute` | Foreground requests use the shared orchestration service; background requests can be persisted as jobs. The CLI resolves workspace/configuration and authorization before execution/enqueue. The service also checks queued/running capacity for optional overflow. |
| Worker lifecycle | `cmd/pandorx/worker_cmd.go:newWorkerCmd`, `runOnce`, `runContinuously` | `--once` drains until no job remains and peers are idle; continuous mode polls. Each worker goroutine obtains an admission slot before claiming, calls `Claim`, runs `executeJob`, and releases its slot. `--concurrency auto` shares the ceiling with overflow; default is 5. `PANDORX_WORKER_MIN_FREE_MB` defaults to 2048 MiB. |
| Claim and lease | `internal/project/app/delegate_jobs/service.go:Service.Claim`; `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:Claim`, `claimOnce` | SQLite selects the oldest eligible `queued` job or a `running` job with expired lease. Conditional update is the claim CAS; it sets owner/lease timestamps and increments `lease_generation`. Recovery is marked when prior state was `running`. The winning update and event append commit together. |
| Job state and policy | `internal/project/domain/delegate_job.go`; `delegate_job_transition.go:ValidateDelegateJobTransition` | States represented: `queued`, `running`, `needs_input`, `awaiting_review_approval`, `done`, `failed`, `expired`, and `skipped`. Transition validation checks actor/from/to; repository predicates enforce ownership and expiry. Human/child input resumes `needs_input` to `queued`; review approval is a separate pause. |
| Heartbeat / ownership | `cmd/pandorx/worker_cmd.go:startHeartbeat`, `renewLease`; SQLite repository `Heartbeat`, `VerifyLease` | Heartbeat interval is one third of lease TTL, capped at one minute; transient SQLite contention gets up to three bounded attempts. A failed heartbeat is sent to the execution goroutine and cancels its context. SQLite heartbeat and `VerifyLease` require matching job, owner, generation, `running` state, and an unexpired lease. Heartbeats update lease/heartbeat timestamps; they do not add lifecycle events. |
| Run / result | `cmd/pandorx/worker_cmd.go:executeJob`; `internal/orchestration/adapters/delegation`; `internal/orchestration/app/run_flow` | Rechecks delegation authorization, optionally skips a completed ticket, creates/reopens an isolated job worktree when applicable, and invokes the same governed delegation composition. `needs_input` and `awaiting_review_approval` persist pause state; ordinary success completes the Job. Failures use the lease-fenced failure methods. |
| Worktree and checkpoint | `internal/orchestration/app/run_flow/worktree.go:WorktreeManager.CreateWithOptions`, `ReopenInput`, `JobWorktree.Checkpoint`, `HandlePostJob`; `worker_cmd.go:executeJob` | Before a successful non-input result is finalized, the worker checks context and lease, then attempts a bounded Git checkpoint. A lease loss cancels work and preserves the worktree; successful transient worktrees are cleaned after handling, while ticket worktrees are retained. Checkpoint failure is logged and is best effort unless execution was cancelled or timed out. |
| Durable state events | `internal/project/adapters/sqlite/delegate_job_events_sqlite.go:appendJobEventTx`, `mutateWithEvent`, `ListJobEvents`; `internal/shared/platform/sqlite/schema_workspace.go` | `delegation_group_events` is the shared cursor store for group and Job events. Job mutations append `job_state` rows in the same transaction as CAS/state updates, including ungrouped jobs. `pandorx job events` and group readers consume the durable history. Rows carry before/after state, actor/cause codes, lease generation, lineage/job IDs and timestamp; they do not copy prompt/output into the event. |
| Native overflow decision | `internal/orchestration/app/delegate/native_overflow.go`; `internal/orchestration/app/delegate/service.go:externalSaturated`; `internal/orchestration/app/native_fallback/overflow.go:Overflow.Divert` | A background non-planning request can divert when valid running leases plus queued jobs meet/exceed the concurrency ceiling, a host is supplied, the overflow port exists, and the project policy allows it. The fallback service reserves a `capacity_saturated` record and returns host, native agent, fallback ID and session. This request is returned to the host and is not enqueued as a Job. |
| Native overflow policy / closeout | `cmd/pandorx/native_overflow_cmd.go`; `cmd/pandorx/native_fallback_cmd.go`; `internal/orchestration/app/native_fallback/service.go` | `pandorx delegation native-overflow allow|revoke|status` manages the project policy. `pandorx delegation native-fallback begin|finish|status` handles a separately authorized native fallback record. `begin` validates effective delegation authorization, cause, host capability/depth, task and acceptance; `finish` requires an outcome and evidence. Overflow and unavailable-provider fallback are distinct causes/flows. |
| Job observers | `cmd/pandorx/status_cmd.go`; `cmd/pandorx/job_cmd.go:newJobWaitCmd`, `newJobWatchCmd`; `cmd/pandorx/job_events.go` | `status` reads Job/lineage state; `job wait` polls until a result/timeout; `status --watch` streams the per-job activity log; `job events` pages the durable lifecycle journal. These have different sources and semantics: the activity stream is not the durable state-event feed. |
| MCP surface | `cmd/pandorx/main.go:newRootCmd`; `cmd/pandorx/capability_cmd_test.go:TestPandorxDoesNotShipAnMCPCommand`; `cmd/pandorx/delegate_cmd.go` | No first-party MCP server command is registered in this CLI composition. The CLI comment says it runs the same governed delegation as the former MCP delegate tool, and architecture tests guard the retired MCP adapter import. MCP server configuration/materialization for external agents remains a separate capability and does not establish a current Pandorx MCP transport. The Plan Maestro lists MCP as a target entry point; that path is not present in this observed CLI composition. |

## Relevant state path

| From | To | Trigger / evidence |
|---|---|---|
| — | `queued` | Enqueue validates the initial state and persists the request; enqueue event is appended transactionally. |
| `queued` | `running` | Worker claim CAS wins; generation increments and claim event is appended. |
| `running` | `running` | Claim recovers an expired lease; generation increments and cause distinguishes lease recovery. |
| `running` | `done` / `failed` / `expired` / `skipped` | Worker terminal update with current fenced lease; state event is in the same transaction. |
| `running` | `needs_input` / `awaiting_review_approval` | Worker persists a human checkpoint/pause with its lease. |
| `needs_input` | `queued` | Human answer or child checkpoint makes the job claimable again. |
| `needs_input` / `awaiting_review_approval` | `done` or back to review | Administrative resolution path. |
| `queued` | `expired` | Queue TTL expiry; separate from `ExpireClaimed`, which requires the running lease. |

The list is the path relevant to this characterization, not a complete specification of every Job API. The canonical transition validator is `internal/project/domain/delegate_job_transition.go`; SQL predicates and service methods remain part of the contract.

## Existing test map

| Test | What it covers | Execution in this characterization |
|---|---|---|
| `cmd/pandorx/worker_cmd_test.go:TestWorkerEnqueueClaimCycle` | Enqueue and claim command/service path. | Source inspected; not run here. |
| `cmd/pandorx/worker_cmd_test.go:TestWorkerBackgroundThenExecuteMatchesSync` | Background and synchronous execution consistency. | Source inspected; not run here. |
| `cmd/pandorx/worker_lease_integration_test.go:TestExecuteJobSuccessfulFlowPublishesCompletion` | Full successful worker execution with a mock provider, temporary workspace/SQLite DB, and completion result/event. | **Run:** passed; output recorded below. |
| `cmd/pandorx/worker_lease_integration_test.go:TestExecuteJobLeaseLossCancelsProviderAndPreservesNewOwner` | A reclaimed lease cancels the old provider flow and prevents overwriting the new owner's result. | Source inspected; not run here. |
| `cmd/pandorx/worker_lease_integration_test.go:TestExecuteJobDoesNotCheckpointAfterLeaseIsReclaimed` | Prevents a stale worker from committing after a newer claim. | Source inspected; not run here. |
| `cmd/pandorx/worker_lease_integration_test.go:TestExecuteJobCancelsGitCheckpointWhenLeaseIsLost`, `TestExecuteJobFailsWhenGitCheckpointTimesOut` | Cancellation and timeout behavior during Git checkpoint. | Source inspected; not run here. |
| `cmd/pandorx/worker_admission_test.go` | Worker concurrency and admission gate behavior. | Source inspected; not run here. |
| `internal/orchestration/app/delegate/native_overflow_test.go:TestBackgroundDelegationOverflowsToNativeWhenSaturated`, `TestOverflowNeedsTheHost` | Capacity calculation, host requirement, and the external queue path. | Source inspected; not run here. |
| `internal/orchestration/app/native_fallback/overflow_test.go:TestOverflowReservesTheConfiguredNativeAgent`, `TestOverflowRefusesWithoutPolicyOrWithBadInput` | Policy, validation, native-agent mapping, and reservation. | Source inspected; not run here. |
| `cmd/pandorx/capability_cmd_test.go:TestPandorxDoesNotShipAnMCPCommand` | Ensures the current CLI root has no `mcp` command. | Source inspected; not run here. |
| `internal/project/adapters/sqlite/delegate_job_events_test.go` | Event order, cursor pagination, transaction/race behavior. | Source inspected; not run here. |

### Reproducible run

Command:

```sh
go test ./cmd/pandorx -run '^TestExecuteJobSuccessfulFlowPublishesCompletion$' -count=1
```

Observed on `go1.27.4-X:nodwarf5 linux/amd64`:

```text
ok  github.com/yan2005dris-afk/pandorx/cmd/pandorx  0.047s
```

The test fixture uses `t.TempDir`, points `HOME` and the working directory inside that temporary workspace, opens the workspace SQLite DB there, registers `mock` profiles, and passes `mock.New()` to the worker composition. This demonstrates a successful local execution path without a live provider. It does not demonstrate multi-worker contention, native overflow, checkpoint recovery, or platform-specific behavior.

## Comparison with Plan Maestro v3.0

| Target responsibility | Evidence in this base | Characterization |
|---|---|---|
| SQLite authority, Job lifecycle, lease and recovery | `delegation_jobs`, fenced `Claim`/writes, `lease_generation`, `queued_at`, `started_at`, `heartbeat_at`; transactional Job event journal. | Present for the observed Job flow. |
| Worker pool and concurrency | Worker goroutines in `runOnce`/`runContinuously`; command-local admission gate. | Present, but pool/admission are composed inside the CLI worker command rather than represented as separate runtime packages. |
| Scheduler and admission | SQLite orders claim candidates by `seq`; admission gate enforces a per-process slot ceiling and memory reserve. | Partial. No separate general scheduler was identified in this flow; the inventory does not establish global limits across independent worker processes. |
| Runner and external/native routing | `executeJob` composes run flow; delegate service applies native-overflow policy and capacity check. | Present as service/CLI composition; not identified as a standalone runtime router. |
| Runtime Supervisor and reconciliation/shutdown | Worker honors command context and waits for goroutines on shutdown. | No standalone Runtime Supervisor/composition service was identified in this CLI path. Crash recovery relies on claim reclaiming expired leases; broader reconciliation is outside the evidence collected here. |
| Durable events and observation | SQLite event append shares the mutation transaction; Job cursor query and CLI command exist. | Present for state transitions. Run-flow progress events and job log output are separate streams and should not be mistaken for the durable state journal. |
| CLI / MCP / IPC control | CLI `delegate` and `worker` are registered. Current root has no `mcp` command; retired MCP adapter import is guarded by an architecture test. | CLI present; first-party MCP transport not found in this base. No STDIO/socket/pipe IPC service was identified in the inspected command composition. The Master Plan describes these as target boundaries. |
| Attempts, retries and resource budgeting | Job stores current lease/execution metadata; worker has concurrency and RAM admission. | Partial relative to the target's separate Attempt and broader budget model. This issue records that gap without designing or implementing it. |

### Gaps and limits

- The CLI worker combines loop, admission, execution orchestration, and worktree handling. This is an observed responsibility distribution, not a recommendation by itself to split packages.
- Concurrency and queue saturation use distinct facts: worker slots are per process; overflow counts current valid leases plus queued work against the configured ceiling. The exact behavior under multiple independent worker processes is not established by the successful-path test.
- The mock-provider test is a small reproducible smoke path. It cannot validate real-provider process behavior, host-native spawn behavior, or operating-system differences.
- The current repository contains external-agent MCP configuration/materialization and historical references to a Pandorx MCP delegate tool, but no compiled first-party MCP command in `newRootCmd`. A separate host or removed server outside this repository cannot be characterized from this tree.
- This inventory does not characterize Studio IPC, process supervision, every recovery path, budgets, or complete provider capability negotiation; these remain separate tasks in the master-plan backlog.
