# Runtime supervisor and drain contract (A31.2)

Status: proposed contract; not implemented

## Purpose and boundary

This document specifies an optional, process-local coordinator for orderly shutdown of runtime components that one CLI invocation starts and owns. It is not a daemon, service manager, global process registry, or promise that every Pandorx process is supervised. A command that does not compose a supervisor keeps its existing lifecycle.

The supervisor owns only resources explicitly transferred to it during composition. It may coordinate a worker pool, active executions, provider commands started by those executions, and resources such as a database handle or IPC endpoint only when that same process opened and owns them. It does not own a detached worker merely because another command spawned it, nor a separately invoked broker or STDIO client.

This is a proposed target contract. The behavior inventory below describes `develop` at A31.1 merge commit `e062b0729887c0cb82c830ba4c6117aa6bdecc05`; it is not evidence that the contract exists in the runtime.

## Vocabulary

- **Stop request:** a request to end this process's current runtime lifetime, whether caused by a caller or an OS shutdown signal translated by the command boundary.
- **Drain barrier:** the instant after which the process starts no new admission or Job claim. Claims already in flight at the barrier are accounted for as active work.
- **Grace period:** the configured monotonic interval after the barrier during which active work may finish normally.
- **Quiescent:** all owned workers, execution callbacks, broker handlers, and other resource users have returned; no owned operation can access a resource being closed.
- **Incomplete shutdown:** the grace period expired, cancellation was requested, and the process cannot confirm quiescence or cleanup. It must not report a successful drain.

`worker --once` queue exhaustion and process shutdown are distinct concepts. The existing `Pool.Drain` drains eligible queue work until idle or context cancellation. The supervisor's drain barrier stops new claims and lets only already admitted work finish for a bounded grace period.

## Lifecycle contract

```mermaid
stateDiagram-v2
    [*] --> running
    running --> draining: first stop request / establish drain barrier
    draining --> stopping: all owned work quiescent before grace deadline
    draining --> cancelling: grace deadline expires / cancel active contexts
    cancelling --> stopping: owners and cleanup become quiescent
    cancelling --> incomplete: quiescence or cleanup cannot be confirmed
    stopping --> stopped: close owned resources in dependency order
    stopped --> [*]
```

The transition from `running` to `draining` has one linearization point for this coordinator. It closes local admission for every claim loop it owns before those loops can begin new claims. A claim operation from one of those loops that began before this point is considered in flight: if it succeeds, its returned Job must be registered as active and allowed through the normal execution/cleanup path; if it fails, it creates no active execution. No claim from a loop owned by this coordinator may begin after the barrier. Other worker processes have independent lifecycles and may continue claiming from SQLite; this contract does not stop them. Work remaining unclaimed in SQLite stays eligible under the existing queue policy.

The first stop request starts the grace timer once. Repeated requests are idempotent and do not extend it. If no active work remains, the coordinator may proceed immediately. The grace timer uses a monotonic clock and is a deadline for normal completion, not a promise that the entire operating-system process has exited by that instant.

If the grace deadline expires, the supervisor cancels contexts for active executions it owns and asks their existing process adapters to stop their managed child processes. It then waits for owners to return and perform their required cleanup. The supervisor reports a successful drain only after quiescence and ordered resource closure. If an owner or cleanup cannot be confirmed, the result is `incomplete` (with the timed-out owner/resource identified where possible); it must not close a resource while a live owner may still use it and must not report `drained`.

The contract does not prescribe an unconditional `os.Exit`, a hard-kill policy, or a second process-wide deadline for abandoning live goroutines. Selecting a safe terminal action when cancellation fails remains an implementation decision requiring a platform-aware follow-up; until then, `incomplete` is an error outcome, not permission to claim cleanup succeeded.

## Observable result

The process boundary reports one final supervisor outcome:

| Outcome | Meaning | Success? |
|---|---|---:|
| `drained` | All work admitted before the barrier finished within the grace period; all owned users quiesced and owned resources closed in order. | Yes |
| `deadline_exceeded` | Grace expired and cancellation was requested. This outcome is used only when owners subsequently quiesced and cleanup completed; it records that normal drain did not finish in time. | No |
| `incomplete` | Grace expired or a shutdown/close operation failed and quiescence or cleanup could not be confirmed. Include the failed owner/resource and cause where available. | No |
| `failed` | Shutdown could not establish the barrier or close an owned resource for a non-deadline error. | No |

These are supervisor outcomes, not new Job states or Job events. They must be visible to the command caller and process exit result; a deadline or failure cannot be encoded as successful shutdown. If multiple causes occur, retain the initiating stop cause and report the terminal error separately.

## Active Job semantics

The barrier prevents new claims; it does not cancel queued Jobs and does not create a Job cancellation request. During the grace period, an active Job continues under its current Attempt and lease. If the deadline forces context cancellation, the execution follows the separately approved Job/worker cancellation and persistence rules. A supervisor must not mark a Job `cancelled`, `failed`, or `done` solely because it requested context cancellation; the owning execution path must persist its actual outcome using the existing lease-generation fencing.

In particular, `context cancellation`, `provider process termination`, `Job terminal persistence`, and `external side-effect rollback` are different facts. A supervisor may report a stop request immediately, but may report an active execution stopped only after the owner supplies the evidence defined by its adapter and persistence contract. It cannot promise rollback of already completed local writes or remote provider effects.

This boundary preserves the open design in A15: an explicit user cancellation request and worker/process shutdown are different causes. A31.2 adds no `cancelling`/`cancelled` Job state, cancellation endpoint, authorization rule, or durable cancel-request record.

## Ownership and close order

The owning composition must register dependencies so shutdown follows their ownership, not a global fixed list. The minimum ordering invariant is: stop producers before consumers; wait for resource users before closing their dependencies.

| Resource | Drain action | Close condition / boundary |
|---|---|---|
| Admission and claim loop | Atomically close admission at the drain barrier; stop polling/claiming. | No claim started after the barrier; in-flight claim resolved and registered or rejected. |
| Worker pool and active executions | Let active work finish during grace; after deadline cancel owned execution contexts. | All owned runners return, or outcome is `incomplete`. |
| Heartbeat and lease | Keep the current execution's existing heartbeat/fencing behavior while it remains active; stop it as part of execution cleanup. | No heartbeat goroutine remains. Lease expiry is not proof that a process stopped. |
| Provider subprocess | During grace, allow the invocation to finish; after deadline use the provider adapter's existing cancellation mechanism. | Adapter returns with its platform-specific evidence. Unix process-group behavior does not cover detached descendants; Windows currently manages the direct child. |
| Worktree and temporary execution data | Run the existing checkpoint/preserve/cleanup policy with its independent cleanup context. | Cleanup completes before closing dependencies it uses; otherwise report incomplete and preserve evidence where policy requires. |
| Broker listener, connections, handlers | If and only if composed/owned by this process: stop accepting, close active connections as its contract requires, wait for handlers. | Handlers return before closing their DB/store dependency; remove only an endpoint this process owns. A separately launched broker has its own lifecycle. |
| Database, event writer, and other shared dependencies | Keep open while any execution, heartbeat, handler, checkpoint, or cleanup may use them. | Close after all borrowers quiesce; close errors make the shutdown non-successful. |

The exact component graph may differ by command. The contract requires each resource to have one explicit owner and requires owners to expose completion to the coordinator; it does not require every command to own every row in this table.

## Cancellation input and platform boundary

The command boundary may translate its supported operating-system shutdown notification (for example SIGINT/SIGTERM on Unix or an equivalent console interruption on Windows) into the same stop request used by the runtime. The runtime contract consumes a context/request; it does not depend on Unix signal names. Duplicate notifications do not restart or extend drain.

The supervisor can cancel only work it owns. Existing provider execution uses `exec.CommandContext`; A31.1 records Unix termination of the managed process group and Windows termination of the direct child, with bounded pipe waiting. Detached descendants and detached one-shot workers are outside that guarantee. Implementations must state their platform evidence and may not claim a cross-platform process-tree kill guarantee based only on context cancellation.

Background delegation is a key ownership case: the request command may return after spawning a detached `worker --once`; that worker is not supervised by the request command. If that worker receives its own stop request, its own process-local coordinator can drain resources it opened. A separately started `pandorx job broker` likewise owns its listener and handlers independently.

## Scenario matrix for future implementation tests

| Scenario | Required observable result |
|---|---|
| Stop request while idle | Barrier closes admission; no new claim starts; owned resources close in dependency order; outcome `drained`. |
| Claim starts before barrier and succeeds after it | The execution is tracked as active; it is allowed to finish or is cancelled at deadline; it is never orphaned from shutdown accounting. |
| Claim attempt from a loop owned by this coordinator starts after barrier | No claim is issued by this process; the queued Job remains eligible for another worker under existing queue policy. |
| Active Job finishes within grace | Its existing terminal persistence succeeds under its current fencing; resources quiesce; outcome `drained`. |
| Active Job has not finished at grace deadline | Its context is cancelled; the process does not infer a durable Job cancellation or external rollback. If cleanup completes, outcome `deadline_exceeded`; otherwise `incomplete`. |
| Provider ignores/does not promptly honor cancellation | Platform adapter behavior is observed; shutdown is not reported as drained while its owner remains active. Detached descendants are reported as outside the guarantee. |
| Broker is owned by the same composition | Listener stops before dependent store closes; active handlers finish or shutdown is incomplete. |
| Broker or worker is a separate/detached process | This supervisor reports only its own lifecycle and does not claim to stop or join the other process. |
| DB close fails or occurs while a borrower remains | Outcome is non-successful; implementation must not claim clean shutdown. |
| Repeated stop request | It does not create duplicate drains or extend the original grace deadline. |

These are contract scenarios, not tests run for this document.

## Current behavior versus proposed guarantee

| Topic | Observed at A31.1 base | Proposed contract |
|---|---|---|
| OS signal bridge | No process-level signal-to-context bridge found in `main`. | A command may translate supported stop notifications to one runtime stop request. Whether every command opts in is a composition decision. |
| Worker pool | `worker --once` uses `Pool.Drain`; continuous `Pool.Serve` stops on context cancellation and waits for its runners. | Stop admission at a defined barrier; track in-flight claims; grace then cancel owned executions. |
| Provider cancellation | `exec.CommandContext`; process-tree coverage differs by OS. | Report platform-specific evidence; do not promise detached descendant termination. |
| Detached worker | Background delegate can spawn a detached one-shot worker without waiting for it. | Request process does not supervise it; worker owns its own lifecycle. |
| Broker and DB | Explicit broker command closes listener/connections on context cancellation; command compositions close DB on return. | Close owned producers/handlers before the DB they borrow, only after quiescence. |
| Durable Job cancellation | A15 finds no Job cancellation endpoint or `cancelled` state in its inspected base. | Process shutdown introduces no durable cancellation state or new Job lifecycle semantics. |

## Decisions and questions for implementation planning

1. Which command compositions opt into a supervisor first: continuous worker, `worker --once`, explicit broker, or all of these?
2. What defaults/configuration expose the grace period, and can users override it without changing existing CLI compatibility?
3. Which OS notifications are handled on each supported platform, and does a repeated/higher-priority signal shorten the grace period?
4. What action safely terminates a CLI process if an owned goroutine remains live after context cancellation? The chosen action must not close a dependency under a live borrower or claim successful cleanup.
5. What completion evidence does each provider and cleanup adapter expose before the supervisor may consider it quiescent?

These questions are deliberately not decided by this documentation issue where source evidence is insufficient. A31.3 should implement only the first approved composition/use case and derive tests from the scenario matrix; it must not silently add a daemon or durable Job-cancellation behavior.

## Non-goals

- No mandatory runtime service, daemon, restart manager, or OS service integration.
- No new Job state/event, cancellation API, permission, idempotency record, retry/recovery policy, schema, or IPC contract.
- No guarantee to stop detached workers, detached descendants, remote provider operations, or externally initiated side effects.
- No claim that `worker --once` queue exhaustion and bounded process shutdown have identical semantics.
- No production implementation, CI/test execution, or benchmark in A31.2.

## References

- A31.1 inventory and process ownership: [`runtime-startup-ownership-a31.md`](runtime-startup-ownership-a31.md), produced on the same merge base.
- A15 cancellation contract and its open proposals: [`pdd/progress/cancellation-contract-a15.md`](../../pdd/progress/cancellation-contract-a15.md). Its `cancelling`/`cancelled` states are proposals, not current runtime behavior.
- A31 epic: [#65](https://github.com/yan2005dris-afk/pandorx-harness/issues/65).
