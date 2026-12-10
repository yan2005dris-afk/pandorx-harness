# ADR 0007: Native Embedded Project Memory in bbolt

- **Status:** Accepted
- **Date:** 2026-10-18

## Context

Current agent workflows rely either on stateless single sessions (forgetting prior decisions across runs) or external third-party memory systems (e.g. Engram, remote vector databases) which introduce external dependencies, authentication requirements, and network latency.

`pandorx` already integrates `bbolt` for ACID lineage storage. We must leverage this embedded database to provide first-party, zero-dependency persistent memory for the active project.

## Decision

Introduce a dedicated `project_memory` bucket hierarchy inside `.pandorx/pandorx.db`:

```
.pandorx/pandorx.db
├── lineages/             (Execution records and receipts)
├── capabilities/         (Skills, MCP servers, profiles)
└── project_memory/       (Persistent project-scoped knowledge)
    ├── decisions/        (Architectural and design decisions made)
    ├── patterns/         (Coding conventions and stylistic rules learned)
    ├── gotchas/          (Discovered edge cases, bugs, and peculiarities)
    └── git_profile/      (Git author, remote repository, and branch rules)
```

1. **Memory Record Schema:**
   - `id`: Unique ULID/UUID key.
   - `category`: `decision` | `pattern` | `gotcha` | `git_profile`.
   - `title`: Short searchable summary.
   - `content`: Markdown text detailing context, rationale, and consequences.
   - `created_at` / `updated_at`: Timestamps for freshness scoring.
2. **Dual-Layer Visibility:**
   - Fast binary storage and search inside `bbolt` for the orchestrator.
   - Human-readable mirror automatically written to `.pandorx/MEMORIES.md` and referenced inside `AGENTS.md` for git tracking and developer review.

## Consequences

- Completely offline and local; no external SaaS or background daemon required.
- Survives context compactions and separate sessions.
- Enables the Orchestrator to recall past decisions before formulating new plans.
