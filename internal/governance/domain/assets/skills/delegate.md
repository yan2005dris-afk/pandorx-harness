---
name: pandorx:delegate
description: Delegate tasks and sub-tasks to other agents in the pandorx ecosystem with traced lineage and bounded review.
trigger: pandorx delegate
license: Apache-2.0
---

# pandorx:delegate

Use `pandorx:delegate` to delegate work to typed agent roles (`orchestrator`, `implementer`, `reviewer`) with full lineage provenance and a bounded correction cycle.

## Human decisions

Confirm that the approved plan covers the work and that the user authorized
the delegation. Ask for missing authorization with the role, task, and execution mode.
Check Pandorx’s effective delegation policy and leave review approval enabled unless the user explicitly authorizes automatic review.

Pandorx delegation is available through the CLI. A client that cannot execute
commands cannot start Pandorx delegations. User-configured external MCP servers
remain independent of this workflow.

## CLI Invocation

```bash
pandorx delegation status
pandorx delegate --role implementer --task "Add the /ping healthcheck endpoint" --background --idempotency-key "request-123"
pandorx status <job_id> --json
pandorx job wait <job_id> --json
```

Run `pandorx worker --concurrency 5` in a separate terminal/process before
enqueueing, or run `pandorx worker --once --concurrency 5` after enqueueing to
drain the queue. Reuse an idempotency key only for retries of the same request;
the same key with a different payload is rejected. Status also accepts
`lineage <lineage_id>`, and job commands accept `--workspace`.

## Native fallback

For an authorized implementation, follow the built-in Pandorx skill's
**Fallback nativo de una implementación** procedure. Reconcile any known job or
uncertain CLI dispatch before native execution.
