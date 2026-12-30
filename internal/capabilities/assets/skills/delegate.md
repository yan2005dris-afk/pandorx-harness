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
# Flujo recomendado en 1 comando (encola, abre worker efímero y espera resultado):
pandorx delegate --role implementer --task "Add the /ping healthcheck endpoint" --background --wait --idempotency-key "request-123"
# O si encolas sin --wait (ej. con --group), espera inmediatamente sin preguntar al usuario:
pandorx delegate --role implementer --task "Add the /ping healthcheck endpoint" --background --group "my-group"
pandorx job wait --group "my-group" --json
```

`pandorx delegate --background` starts an ephemeral one-shot worker when
shared capacity is available; no manual worker is needed for the normal flow.
Prefer `--background --wait` (including multiple parallel calls from the host)
so the command blocks until a terminal or human checkpoint state instead of
returning immediately after enqueue. When calling `--background` without
`--wait`, immediately run `pandorx job wait` instead of pausing to ask the user.
`PANDORX_NO_AUTOSTART=1` disables autostart, in which case a manual or external
worker must drain the queue. Reuse an idempotency key only for retries of the
same request; the same key with a different payload is rejected. Status also
accepts `lineage <lineage_id>`, and job commands accept `--workspace`.

For explicit daemon operation, `pandorx worker --concurrency 5` remains
available; the ephemeral process uses `worker --once --concurrency 1`.

## Native fallback

For an authorized implementation, follow the built-in Pandorx skill's
**Fallback nativo de una implementación** procedure. Reconcile any known job or
uncertain CLI dispatch before native execution.
