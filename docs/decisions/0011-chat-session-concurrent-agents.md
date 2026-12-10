# ADR 0011: Chat-Session Concurrent Agent Execution

- **Status:** Proposed
- **Date:** 2026-10-19
- **Supersedes:** none
- **Builds on:** ADR 0010 (chat + lineage panel), run_flow state machine v0.1, `runMu` per-workspace mutex.

## Context

Today a single chat session in `pandorx` executes **one** flow at a time per
workspace. The desktop adapter enforces this with the package-level `runMu`
mutex: while a `RunFlow` or `SendChatMessage` is in flight, every other
invocation blocks until the first finishes (`src/adapters/inbound/desktop/app.go:24-30`).

This is correct for the v0.1 single-agent path (orchestrator → implementer →
reviewer → 4 lenses, all serial inside one flow), but it is **too restrictive
for the chat model** the user is asking for: a user wants to send one
message like *"investigate the auth flow, the API surface, and the DB schema
of this project in parallel, then summarize"* and have the orchestrator fan
the work out to **N agents** (e.g. 4-5 sub-orchestrators or implementers)
that run concurrently, each producing its own lineage, and the chat session
aggregates the results.

The hard requirements we cannot relax:

- The `run_flow` state machine v0.1 still requires `Planning → Implementing →
  Reviewing` per lineage; we do not relax that.
- A single bbolt file (`.pandorx/pandorx.db`) cannot be opened concurrently;
  per-call open/close is the only safe pattern.
- The lineage panel must keep rendering one timeline at a time per chat
  session; we cannot stack 5 panels on top of each other.

## Decision (proposed)

Introduce **chat-session-scoped concurrency** in v0.2: one chat session can
host N parallel agent executions, each with its own `Lineage`, all
attributed to the same chat message id and aggregated into a single
assistant turn once every sub-flow reaches a terminal state.

```
chat session "s1"
├── user message "m_user" (1)
├── assistant message "m_assistant" (1, after fan-out completes)
└── sub-flows (N, parallel)
    ├── lineage "lin-A" (orchestrator + implementer + reviewer)
    ├── lineage "lin-B" (orchestrator only, direct fulfillment)
    ├── lineage "lin-C" (orchestrator + implementer)
    ├── lineage "lin-D" (orchestrator only, direct fulfillment)
    └── lineage "lin-E" (orchestrator + implementer + reviewer)
```

The orchestrator decides fan-out: when it parses a user message and detects
N independent sub-tasks (today: heuristically by counting imperative verbs
or manually via a slash command like `/agents 4 ...`), it spawns N
sub-orchestrators that each run their own lineage. The chat session
serializes the persistence boundary (one bbolt file) but the **provider
calls** (the expensive part — Claude / Gemini API round-trips) happen
concurrently via goroutines.

### Proposed API surface

```go
// New application-level port in internal/chat/application/port.go
type FanoutSpec struct {
    Subtasks   []Subtask          // each becomes one sub-flow
    Aggregator func([]*Lineage) string  // final assistant message content
}

type ChatService struct {
    repo     ChatRepository
    runner   FlowRunner
    fanouter FanoutPlanner        // new
}
```

The `FanoutPlanner` decides whether the message is single-flow (1
lineage) or fan-out (N lineages). Default v0.2: single-flow. Opt-in
through:

- A slash command: `/agents 4 investigate auth, API, DB, tests`
- A switch in the chat panel: "Ejecutar N agentes en paralelo"
- A heuristic the user can disable

### Concurrency boundaries

- **Provider calls** (Claude/Gemini HTTP) — concurrent. Goroutine per
  sub-flow. Bounded by a worker pool of size N (default 4).
- **bbolt open/close** — still serial. Each sub-flow opens its own sink
  handle, uses it, closes. With 4 sub-flows we still only ever have one
  open at a time per sub-flow.
- **ChatRepository** — concurrent. BoltChatRepository is already safe
  because bbolt serializes writes; we just need a per-chat-session
  writer mutex if we want strict ordering of messages.
- **Event bus** — concurrent. The Wails event bus is `runtime.EventsEmit`
  which is safe under concurrent calls; sub-flows can fire
  `lineage:step_record` in parallel and the GUI aggregates by `lineage_id`.
- **Lineage panel** — multi-lineage view. The right panel shows one
  timeline per lineage (collapsible tabs), plus a top-level fan-out
  summary card. v0.2 ships the multi-tab support; v0.3 ships
  cross-lineage aggregation (e.g. merged findings list).

### Provider rate limits

A chat session that fans out 5 sub-flows can burst 5 simultaneous
provider calls. The worker pool caps concurrency but the rate-limit
quotas of the providers themselves are still a concern:

- Claude: 50 RPM on the default tier; 5 concurrent is fine.
- Gemini: 60 RPM on free; 5 concurrent is fine.
- OpenAI: 500 RPM on tier 1; 5 concurrent is fine.

We will surface provider `429` responses as a soft "rate-limited" finding
on the affected sub-flow's lineage, the same way we already surface
provider `StopReason` failures.

## Consequences

### Gains

- Chat becomes a real orchestrator, not just a 1:1 wrapper over
  `run_flow`.
- The lineage panel grows from "1 timeline" to "N timelines per turn"
  without changing the underlying state machine.
- Provider cost is bounded by the worker pool, not by user patience
  with serial execution.

### Costs / Risks

- The orchestrator must understand fan-out. Heuristic + slash command
  is v0.2; an LLM-based planner is v0.3 (see ADR 0009).
- The aggregation function for N sub-flows into one assistant turn is
  a design surface. Default v0.2: concatenate summaries with a header.
- The lineage panel needs per-lineage tab navigation. v0.2 ships a
  minimal switcher; richer aggregation is v0.3.
- Concurrent provider calls multiply the cost of a single user
  message. We must show the projected cost before fan-out runs (a
  pre-flight cost estimator that uses catalog pricing).

## Open questions

1. **Fan-out decision surface.** Heuristic vs LLM vs explicit slash
   command. The three are not mutually exclusive; we ship heuristic
   + slash command first and the LLM planner later.
2. **Cost pre-flight.** Show estimated cost before fan-out, with a
   confirm dialog. Skippable via flag.
3. **Cancellation.** A "Stop all" button that sends a cancellation
   token to all sub-flows. `run_flow.Service` does not have a
   cancellation port yet; v0.2 will need one.
4. **Aggregation format.** Header + per-sub-flow summary? Table? The
   desktop has more room than CLI; choose per surface.
5. **Failure mode.** If sub-flow B fails but A/C/D succeed, do we
   surface the failure in the assistant turn or hide it? v0.2
   surfaces as a "partial success" tag.

## Out of scope for this ADR

- Multi-workspace concurrency (still mutexed by workspace in v0.2).
- LLM-based fan-out planner (ADR 0009 territory).
- Streaming tokens per provider (separate concern).
- Persisting the fan-out spec for replay / resumability (v0.3+).
