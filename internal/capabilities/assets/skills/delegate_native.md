---
name: pandorx:delegate
description: Delegate tasks to native host subagents following Pandorx PDD rules in single-provider mode.
trigger: pandorx delegate
license: Apache-2.0
---

# pandorx:delegate (Single-Provider Native Mode)

In single-provider mode (`multi_provider_delegation: false`), external
multi-provider CLI delegation is disabled.

The orchestrator spawns native subagents of the active host provider (e.g.
`invoke_subagent` in Antigravity, subagent tasks in
Claude Code, or native subagents in Codex / OpenCode).

## Human decisions

Confirm that the approved plan covers the work and that the user authorized
the delegation. Ask for missing authorization with the role, task, and execution mode.
Present the implementer’s evidence and wait for the user’s review decision before spawning a reviewer, unless the user explicitly authorizes automatic review.

## Native Execution Protocol

1. **Implementer Role**:
   - Spawn a native implementer subagent.
   - The subagent implements changes using TDD, respects work unit commits with `Risk:` annotations,
     and records execution evidence in `pdd/active/<slug>.md`.

2. **Reviewer Role**:
   - Spawn a separate native reviewer subagent.
   - Evaluates the work under the 5 native review lenses:
     1. Risk
     2. Resilience
     3. Readability
     4. Reliability
     5. Business Invariants (`S1..Sn`)
   - Writes findings to `pdd/active/<slug>.md`.
