---
name: pandorx:sync
description: Synchronize technical documentation from Context7 into local knowledge storage and refresh agent configurations.
trigger: pandorx sync
license: Apache-2.0
---

# pandorx:sync

Use `pandorx:sync` to download and cache official library documentation from Context7 into the local knowledge store, or to synchronize skills, roles, commands, and user-configured external MCP servers across installed coding agents.

## CLI Invocation

```bash
pandorx sync
pandorx sync --dry-run
pandorx knowledge sync
```

Use `pandorx knowledge search` to query cached documentation and
`pandorx knowledge remember` to store verified findings with `source_url`.
