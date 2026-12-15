# Task: Define runtime supervisor and drain contract (A31.2)

Slug: define-runtime-supervisor-drain-a31-2
Status: progress
Date: 2026-12-15

## Context

Issue A31.2, candidate in epic #65, follows A31.1 (PR #148) and A15 (#41). The audit finds component-level cancellation but no common process shutdown order or drain deadline. It also records detached one-shot workers and Unix/Windows differences in provider process termination. This task specifies a portable, testable contract before any implementation.

## Specs

S1. Define the supervisor as an optional coordinator for resources owned by one composed runtime process/command, not as a mandatory daemon.
S2. Define the drain request's process-local linearization point and guarantee that claim loops owned by that process do not admit new work after it; state how concurrent claims are resolved and clarify that other worker processes are unaffected.
S3. Define observable shutdown phases, a bounded grace deadline, deadline behavior, and terminal outcomes that distinguish full drain from timeout or failure.
S4. Specify ownership and close ordering for active jobs, heartbeat/lease, providers, worktrees/temporary files, pool, broker endpoints/connections, and databases. Respect A15 and do not assume durable cancellation without evidence.
S5. Define portable cancellation input and process-tree guarantees; document the Unix/Windows boundary and detached-worker exclusion.
S6. Provide a scenario matrix with observable expectations, current-vs-proposed guarantees, open questions, and explicit non-goals, suitable for deriving future tests.

## Tasks

- [ ] T1: Verify A31.1 and A15 references and distinguish observed behavior from proposals.
- [ ] T2: Write `docs/architecture/runtime-supervisor-drain-contract-a31.md` with the contract, lifecycle sequence, resource matrix, deadline/outcome semantics, and verification scenarios.
- [ ] T3: Run PDD strict validation and `pandorx pdd doctor`; review links, scope, and diff size against `develop`.
- [ ] T4: Record evidence in the living plan; leave implementation and issue closure for subsequent approved work.

## Acceptance

- The contract answers the questions in plan Section 5 and distinguishes success, deadline exceeded, and failure.
- It does not promise supervision of detached workers or identical OS process-tree semantics.
- No production source, CLI, protocol, schema, or runtime behavior changes.
- Plan validation passes and total PR diff remains below 600 lines.

## Log

- L1: Scaffolded for A31.2 on branch `plan/define-runtime-supervisor-drain-a31-2`, based on `origin/develop` at merge commit `e062b0729887c0cb82c830ba4c6117aa6bdecc05`.
- L2: Searched project memory for prior A31.2 supervisor/drain decisions; no relevant decision found.
