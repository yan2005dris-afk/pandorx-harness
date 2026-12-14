# Task: Verify Codex host integration for Job STDIO (A26 / #52)

Slug: verify-codex-host-job-stdio-a26
Status: proposed
Date: 2026-12-14

## Context

A25 (#51) adds a local JSON-RPC/NDJSON STDIO transport. It is deliberately not an MCP server. A26 must characterize what the Codex MCP host does with a persistent local stdio process and with server-originated notifications before Pandorx chooses an integration path.

## Specs

- **S1 — Process lifetime:** In one Codex CLI interactive session, record whether the same probe-server PID survives a pending tool call and subsequent user turns. Record Codex version and the exact surface used.
- **S2 — Bidirectional pending call:** While a probe tool call is waiting for a synthetic event, deliver that event through the same live stdio process; record whether the tool result reaches Codex and the agent continues without restarting the process/session.
- **S3 — Idle notification:** Send a valid server-originated MCP notification when no tool call is pending. Distinguish receipt/logging by the host from scheduling a new model turn; record observed evidence and limits.
- **S4 — Fallback:** Based on results, document a reproducible integration fallback (for example, a bounded pending tool call or explicit polling/follow-up). Do not claim unsolicited notifications wake the agent unless the experiment proves it.
- **S5 — Isolation:** Use synthetic data and a minimal experiment-only MCP stdio probe. Do not connect it directly to the A25 custom protocol, modify production behavior, or edit global Codex configuration.

## Acceptance

- A reproducible procedure records commands, Codex version/surface, server PID/start count, event timestamps, whether a new turn was scheduled, and pass/fail/inconclusive evidence for each spec.
- The report clearly separates MCP host behavior from the custom A25 JSON-RPC binding.
- The documented fallback is supported by the observed result; limitations are explicit.
- No production code or user-global configuration changes.

## Dependencies

- A25 (#51) merged by PRs #125 and #126.
- Next after this task: A27 (#53).

## Log

- L1: Scaffolded after inspecting issue #52 and querying Pandorx knowledge. The knowledge result was an unrelated community item; no approved project memory was found for Codex host wake-up semantics. Official Codex MCP documentation was consulted; findings and source are recorded in the PDD plan.
