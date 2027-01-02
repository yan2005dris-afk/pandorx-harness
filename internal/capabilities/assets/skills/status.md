---
name: pandorx:status
description: Check the status of active work items, queued background jobs, and execution lineage.
trigger: pandorx status
license: Apache-2.0
---

# pandorx:status

Use `pandorx:status` to inspect active PDD work items, monitor background delegations, and audit execution lineage.

## CLI Invocation

```bash
pandorx status
pandorx status --json
pandorx status <job_id> --watch --json
pandorx status <job_id> --watch --follow-checkpoints --json
pandorx lineage show <lineage_id>
```

`pandorx status` is read-only. It reports PDD work items, delegation jobs,
role/model assignments, and workspace initialization/authorization. Use
`--json` for the same four sections as machine-readable JSON.

Use `pandorx status <job_id|lineage_id> --json` for the current execution
state, and `pandorx status <job_id> --watch --json` to follow a job live: it
emits one NDJSON event per change (`state`, `phase`, `activity`,
`heartbeat_alive`, `review`) and returns when the job reaches a terminal or
human checkpoint state. Add `--follow-checkpoints` to follow durable job
transitions across `needs_input` and `awaiting_review_approval`.
`pandorx job wait <job_id> --json` is a blocking wait that prints nothing
until the job ends and then emits the final result; use it to wait for
completion, not to display progress. Activity reflects what the agent reports
(edit/test tool calls), not proof that the change is correct: verify the
worktree with `git diff` and the lineage review.

For work items use `pandorx pdd list`, `pandorx pdd read <slug>` or
`pandorx pdd next`.
