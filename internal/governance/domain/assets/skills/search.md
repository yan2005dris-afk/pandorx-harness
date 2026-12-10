---
name: pandorx:search
description: Query project memory, architectural decisions, and the global 3-tier knowledge cascade.
trigger: pandorx memory search
license: Apache-2.0
---

# pandorx:search

Use `pandorx:search` to search project-scoped architectural decisions and the global technical knowledge base (local cache, Context7, and community reports), and to persist new findings with provenance.

## CLI Invocation

```bash
pandorx memory search "<query>"
pandorx knowledge search "<query>"
```

Use `pandorx memory search|remember|relate|related` for project records and
`pandorx knowledge search|remember` for technical knowledge. Writes require a
verified `source_url`; see each command's `--help` for its arguments.
