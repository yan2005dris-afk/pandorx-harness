# Task: Implement minimal graceful drain for continuous worker (A31.3)

Slug: implement-minimal-worker-drain-a31-3
Status: progress
Date: 2026-12-15

## Context

A31.3 is the next candidate in epic #65 after A31.2 (PR #149). Dependency A10 #36 and A15 #41 are closed. The A31.2 contract is intentionally process-local and says that the first implementation should opt in one composition only. Current `Pool.Serve` shares the cancellation context between claim loops and runners, so it cannot stop claims while allowing active work a grace period.

## Specs

S1. Stop claims for this process at one barrier, including concurrency with claims already in flight. Other worker processes continue independently.
S2. Separate the claim-loop context from active-runner context. Keep active runners uncancelled during a positive, configurable grace period; cancel them when that period expires, then wait for runner and existing cleanup completion.
S3. Opt in only continuous `pandorx worker`; add `--shutdown-grace` with a proposed default of 30s. Keep `worker --once` semantics unchanged. Use parent-context cancellation plus SIGINT/SIGTERM on Unix and `os.Interrupt` on Windows.
S4. Preserve current Job state, Attempt, lease-generation fencing, provider cancellation, and worktree-preservation policy. The supervisor does not write a new terminal Job state. Report grace expiry as a command error after cleanup; never claim a clean drain.
S5. Test concurrency 1 and N, in-flight claim races, work completing during grace, grace expiry and cooperative cancellation, admission release, and a controlled child process. Do not promise a total exit bound if an owned runner fails to respond.

## Tasks

- [x] T1: Implement and test the worker-pool drain behavior with separate claim and runner cancellation.
- [x] T2: Wire the behavior into continuous `pandorx worker`, with platform-aware signal context and a positive `--shutdown-grace` duration.
- [x] T3: Verify Job persistence/fencing and resource close order remain on the current execution path.
- [x] T4: Run targeted package and controlled-process tests; record OS-specific evidence and limitations.
- [x] T5: Validate PDD, diff, and 600-line size before requesting review.

## Acceptance

- No claim from this process starts after its drain barrier; successful in-flight claims are tracked through runner cleanup.
- Existing active work can finish normally during the configured grace period.
- On expiry, active execution contexts are cancelled, the pool waits for owned runners/cleanup, and the command returns a recognizable non-success result after cleanup.
- Existing `worker --once`, Job states, lease fencing, recovery policy, and detached-worker ownership remain unchanged.
- Controlled-process tests prove the expected cancellation path without real provider calls or user data.
- PDD strict validation, `pandorx pdd doctor`, relevant tests, whitespace check, and PR diff size are recorded.

## Log

- L1: PDD scaffolded on `plan/implement-minimal-worker-drain-a31-3` from `origin/develop` at `4afda3d` (merge PR #149).
- L2: Verified #36 is closed and read the integrated A31.2 contract, `Pool.Serve`, worker command wiring, pool tests, and Go signal documentation.
- L3: Implemented process-local claim barrier and grace-period runner cancellation; continuous worker only opts in. `worker --once` remains on `Pool.Drain`.
- L4: Linux targeted tests, workerpool race test, vet, and Windows/macOS cross-compilation passed; see Section 8 of the living plan for exact commands and the interrupted full package run.
