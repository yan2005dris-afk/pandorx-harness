# Runtime startup, shutdown and ownership (A31.1)

Observed base: `develop` at `d2352458a16e193e896457cc59a0f0aeea2c18e3` (merge PR #147).

Related epic: [#65 — A31 Runtime Supervisor y lifecycle](https://github.com/yan2005dris-afk/pandorx-harness/issues/65).

Prior inventory: [runtime-characterization-v1.md](runtime-characterization-v1.md), produced for #27.

This audit describes code visible at the stated base. A listed test is evidence of an assertion in the repository; it was not executed for this read-only work item. The Plan Maestro describes a target architecture and is not evidence that a supervisor exists.

## Findings

- Pandorx is composed as a Cobra CLI. `main` calls `newRootCmd().Execute()` and exits on error; the root registers `run`, `delegate`, `worker` and `job` commands. It does not compose a process-wide service container or register an OS signal handler (`cmd/pandorx/main.go:52-109`; a repository search for `signal.Notify`, `signal.NotifyContext` and `os.Interrupt` found none in production Go files).
- Most runtime resources are scoped to one command invocation. `run` opens its workspace and knowledge databases and defers both closes. Delegation and worker commands use `BuildDelegationConfig`, which opens a workspace sink and returns a close function; callers defer it (`internal/orchestration/adapters/cli/cli_run.go:44-96`, `delegation_composition.go:59-85,161-175`). Repositories and services borrow the open DB handle from this composition.
- The worker has two explicit modes. `worker --once` calls `Pool.Drain`; a worker without `--once` calls `Pool.Serve`. The pool owns its per-process goroutines and waits for them when the context is cancelled. `Drain` stops taking new work when its context is done; `Serve` waits for cancellation and its goroutines, then returns `ctx.Err()` (`cmd/pandorx/worker_cmd.go:31-130,166-209`; `internal/orchestration/app/workerpool/pool.go:94-206`).
- The worker command owns the pool, admission gate and workspace DB for the process. Each job execution owns its heartbeat goroutine, temporary job directory and, when applicable, an isolated Git worktree. Heartbeat failure cancels execution. Worktree checkpoint/cleanup receives a detached cleanup context capped at 30 seconds; post-job policy can clean or preserve the worktree (`cmd/pandorx/worker_cmd.go:217-240,254-285,462-535,604-612`; `internal/orchestration/app/run_flow/worktree.go:362-513`).
- Background delegation can start a one-shot worker, but that worker is deliberately detached from the request. `WorkerSpawnerExec` starts `pandorx worker --once`, closes its log handle after spawn and releases the child process; it does not wait on or own the child's later shutdown. Unix starts a new session; Windows uses detached process flags. Autostart can be disabled with `PANDORX_NO_AUTOSTART=1` (`cmd/pandorx/delegate_cmd.go:127-173`, `internal/orchestration/adapters/process/worker_spawner.go:27-165`, `worker_spawner_unix.go:10-22`, `worker_spawner_windows.go:17-48`). This is bounded queue execution, not a runtime supervisor.
- Provider CLI processes use `exec.CommandContext`. Cancellation on Unix terminates the managed process group, including descendants that stay in it; detached descendants are outside that guarantee. On Windows it terminates the direct child and bounds pipe wait with `WaitDelay` (`internal/orchestration/adapters/providers/cliexec/cliexec.go:98-115`). Git worktree commands also use `exec.CommandContext` (`internal/orchestration/app/run_flow/worktree.go:580-584`).
- Job STDIO runs in its own CLI process. The local Unix socket or Windows named-pipe broker is a separate, explicit `pandorx job broker` command; the root does not start it automatically. Broker context cancellation closes its listener and active connections and waits for handlers. Unix endpoint close removes only the same socket file it created and verifies ownership (`cmd/pandorx/job_cmd.go:34`, `job_unix_broker.go:24-76`, `job_windows_broker.go:20-68`, `job_subscription_broker.go:46-119`, `job_unix_endpoint.go:44-54,189-211`).
- The process-level graceful shutdown contract is incomplete. `main` does not translate SIGINT/SIGTERM into the Cobra context, and there is no shared supervisor to coordinate worker, provider processes, broker, DB and observers. Cancellation behavior exists at component boundaries, but the CLI does not define a common drain deadline or a process-wide shutdown order. A worker cancellation can wait for its provider to return; tests explicitly cover that wait (`cmd/pandorx/worker_lease_integration_test.go:128-205`).

## Process and ownership map

| Entry point / mode | Starts and owns | Shutdown / resource boundary |
|---|---|---|
| `pandorx run` | One command invocation; opens run DB, knowledge DB, provider registry, run-flow service. | Synchronous return/error; both DB handles and optional live writer are deferred by the command. Provider cancellation follows `cmd.Context()`. |
| `pandorx delegate` foreground | One command invocation; opens delegation composition and runs the governed service. | Closes workspace sink when the command returns. Provider/process ownership follows the run-flow adapter and provider. |
| `pandorx delegate --background` | Enqueues durable work; selected orchestrator path may start a detached `worker --once`. | The request process closes its own DB composition. The child worker opens its own DB and ends after drain; parent gets a PID result but does not supervise or join it. |
| `pandorx worker --once` | One process-local pool, admission gate, workspace sink; one goroutine per configured slot. | Drain returns when queue is empty and active work is idle, or context cancellation unwinds workers. Command then closes its sink. |
| `pandorx worker` | Same resources as `--once`, with continuous claim/poll loops. | Context cancellation stops polling and waits for workers; `Serve` returns the context error. No signal-to-context bridge was found in `main`. |
| Provider subprocess | Provider adapter owns direct child and captured streams; context and optional timeout control the invocation. | Platform behavior differs: Unix process group vs Windows direct child. Detached descendants are not guaranteed to stop. |
| `pandorx job stdio` | One STDIO session, one frame-reader goroutine and polling ticker. | Context cancellation closes an `io.Closer` input; EOF/cancel ends the command. No background runtime is retained by this command. |
| `pandorx job broker --socket/--pipe` | Explicit broker process, endpoint/listener, bounded connection handlers. | Context closes listener and active conns, waits for handlers, then endpoint closes/removes its owned endpoint. No automatic daemon or restart manager. |

## Lifecycle sketch

```mermaid
flowchart TD
  CLI[ pandorx process ] -->|run| Run[run-flow invocation]
  CLI -->|delegate foreground| Direct[governed delegation]
  CLI -->|delegate background| Queue[(SQLite job store)]
  Queue -->|eligible autostart| Spawn[detached worker --once]
  Spawn --> Queue
  Worker[pandorx worker] -->|open composition and DB| Pool[process-local worker pool]
  Pool -->|claim and run| Job[provider, heartbeat, worktree]
  Broker[pandorx job broker, explicit] -->|durable reads| Queue
  Stdio[pandorx job stdio, explicit process] -->|durable reads| Queue
```

The diagram shows separate process/command lifetimes, not a parent-owned runtime graph. SQLite is the shared durable boundary for jobs; memory admission and pool goroutines are process-local.

## Existing tests to consult

These are source-level coverage references only; A31.1 did not run tests.

- `internal/orchestration/app/workerpool/pool_test.go`: `TestServePollsUntilCancellationAndReleasesAdmission`, `TestDrainUsesOneRunnerContractAtConcurrencyOneAndN`.
- `cmd/pandorx/worker_cmd_test.go`: `TestWorkerRunOnceAdmissionConcurrency`, `TestWorkerRunOnceContinuousDrain`.
- `cmd/pandorx/worker_lease_integration_test.go`: `TestExecuteJobExternalCancellationStopsProviderAndCleansUp`, `TestExecuteJobCancellationWaitsForProviderReturn`.
- `internal/orchestration/adapters/process/worker_spawner_test.go`: detached worker spawn and platform behavior.
- `internal/orchestration/adapters/providers/cliexec/process_tree_unix_test.go` and `process_tree_windows_test.go`: cancellation boundary differs by OS.
- `cmd/pandorx/job_stdio_test.go`: `TestJobStdioContextCancellationClosesInput`.
- `cmd/pandorx/job_unix_endpoint_test.go`, `job_unix_broker_hardening_test.go` and `job_unix_broker_test.go`: Unix broker and endpoint ownership. No Windows-specific broker test file was found in the source listing; Windows broker behavior is therefore only mapped from source in this audit.

## Follow-up decision

A31.1 supports continuing to A31.2, but only to specify an optional supervisor/drain contract. A31.2 should decide whether normal CLI cancellation must bridge OS signals, the deadline for draining active jobs, how provider children and detached workers are treated, and the close order for DBs/endpoints. Do not infer a required daemon or implement lifecycle changes from this audit. Keep A31 #65 open until its remaining candidates are resolved.

## Limits

- This is a code and test-source audit; tests and runtime processes were not started.
- Process cancellation differs by OS, and detached descendants are explicitly outside the Unix provider-group guarantee.
- No performance, forced-kill, restart, or service-manager behavior was measured.
- `pandorx code lookup` returned no symbols and `pandorx code navigate references` returned `status: disabled`; the audit expanded through AST outlines, source reads and repository-wide searches.
