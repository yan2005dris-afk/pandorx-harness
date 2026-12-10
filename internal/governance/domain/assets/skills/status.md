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
pandorx lineage show <lineage_id>
```

`pandorx status` is read-only. It reports PDD work items, delegation jobs,
role/model assignments, and workspace initialization/authorization. Use
`--json` for the same four sections as machine-readable JSON.

Use `pandorx status <job_id|lineage_id> --json` for execution state,
`pandorx job wait <job_id> --json` to wait for a job, and `pandorx pdd list`,
`pandorx pdd read <slug>` or `pandorx pdd next` for work items.
