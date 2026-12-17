# Prompt assembly, compaction and token budgets (A42.1)

Observed base: `develop` at `98f4c986204b232ba739e119bf3d115dc8abdb33`.

Related epic: [#76 — A42 Contexto y paquetes reproducibles](https://github.com/yan2005dris-afk/pandorx-harness/issues/76).

Prior inventory: [runtime-characterization-v1.md](runtime-characterization-v1.md), produced for #27; [runtime-startup-ownership-a31.md](runtime-startup-ownership-a31.md), produced for #65.

This audit describes code visible at the stated base. A listed test is evidence of an assertion in the repository; it was not executed for this read-only work item. The Plan Maestro describes a target architecture and is not evidence that a component exists or is wired.

## Findings

- The context subsystem is split in two and neither half is complete. `internal/context_mgmt` holds a block-based prompt builder, a deterministic compactor and domain budget types. No production code imports `context_mgmt/app/prompt` or `context_mgmt/app/compaction`; only the domain package is consumed, by recall and the CLI (`internal/project/app/recall/service.go:10,54,63`; `cmd/pandorx/main.go:31,161,209`). The live prompt paths live in `internal/orchestration/app/run_flow`, `internal/orchestration/adapters/tui` and `internal/orchestration/app/delegate`.
- The prompt builder is dead code at this base: it separates static/cacheable from dynamic blocks and computes a cache breakpoint (`internal/context_mgmt/app/prompt/builder.go:159-227`), but its only callers are its own tests. The same is true of the deterministic compactor (`internal/context_mgmt/app/compaction/compactor.go:91-117,126-193`).
- Chat-history compaction exists but is not wired into the live TUI chat. `compact_context` implements a 70%-of-window trigger, anchor preservation and summary replacement (`internal/chat/app/compact_context/service.go:54-63,97-123,166-218`; `strategy.go:9-21,36-48,67-156`), and `send_message` invokes it before dispatch (`internal/chat/app/send_message/service.go:150-197`). `send_message.NewService` is called only by tests, and the SQLite adapter only satisfies its port interface (`internal/chat/adapters/sqlite/chat_repository_sqlite.go:18-26`). The TUI has no `/compact` command or compactor reference; `rg -i compact` over `internal/orchestration/adapters/tui` and `cmd/pandorx` finds only unrelated banner/plan text.
- The live conversational chat bounds replay by message count, not tokens: the last 20 messages (`internal/orchestration/adapters/tui/chat_conversation.go:37-42,65-84`), with the cut surfaced to the user (`chat_conversation.go:88-113,196-202`). Providers with a server-side session (Claude, Codex) ignore the replay and resume their own session (`internal/orchestration/adapters/providers/claude/claude.go:112-130`; `codex/codex.go:78-90`); replay-based providers consume it (Gemini `gemini.go:222`, MiniMax `minimax.go:100`, Ollama `ollama.go:227-235`, OpenCode `opencode.go:459-470`, Antigravity `antigravity/conversation.go:14-30`).
- Flow prompts are assembled per role by string concatenation, not by a shared assembler. Each role function decides which sources it prepends or appends: orchestrator (`internal/orchestration/app/run_flow/service.go:1209-1276`), planner (`1278-1355`), implementer (`1733-1823`), correction (`1900-2010`), reviewer lenses (`review_lenses.go:36-132`), plan review (`service.go:1505-1590`) and delegated work (`run_delegated.go:593-676`). The `renderContext`/`toMap` type is the closest thing to a shared contract (`internal/orchestration/app/run_flow/types.go:132-188`).
- Source precedence is positional and differs by role. Orchestrator and planner prepend the project profile before the memory block before the rendered template (`service.go:1231-1246,1302-1314`); implementer and correction prepend only memory and rely on the template for `{{project_profile}}` (`service.go:1756-1764,1951-1959`); the reviewer prepends only the lens mandate (`review_lenses.go:78-84,134-141`). Text is never replaced by later text, so "precedence" is really concatenation order.
- Template substitution is lenient: `renderPrompt` leaves an unknown `{{var}}` literal in the prompt (`service.go:2260-2269`), and `toMap` only sets `project_profile`, `lens` and `lens_mandate` when non-empty (`types.go:173-181`). A template that references a source that is absent leaks the placeholder into the model prompt.
- Memory recall is bounded at more than one layer and the effective cap is not the port constant. `run_flow` asks for `DefaultRecallTokenBudget = 1200` (`internal/orchestration/app/run_flow/port.go:85-86`), while the CLI retriever caps to 1000 total and 750 for memory (`cmd/pandorx/main.go:148-151,226-227`). Tiered technical knowledge is appended after that budget with no token check (`cmd/pandorx/main.go:171-187`; `internal/orchestration/adapters/docretriever/composite.go:47-76`).
- Token accounting uses four incompatible estimators: the heuristic counter (`internal/context_mgmt/domain/token_counter.go:27-118`), the prompt builder's `len/4` (`internal/context_mgmt/app/prompt/builder.go:260-265`), the compactor's `len/4` (`internal/context_mgmt/app/compaction/compactor.go:288-294`), and chat compaction's use of provider counts when present, else `len/4` (`internal/chat/app/compact_context/service.go:42-52`). The token/cost gate reads provider-measured counts (`internal/orchestration/app/gates/token_budget_gate.go:26-58`).
- The flow token/cost budget is checked only inside the correction loop, before a correction attempt (`service.go:1026-1033`). A flow that never enters correction can exceed `FlowSpec.MaxTokens`/`MaxCostUSD` (`internal/orchestration/domain/flow.go:43-44`). Unmeasured steps are skipped by the gate (`token_budget_gate.go:61-73`).
- Provenance is recorded at the lineage and step level but cannot reconstruct a prompt. `StepRecord` stores `PromptHash`, output, token/cost with measured flags (`internal/orchestration/domain/receipt.go:87-121`), yet `PromptHash` is usually the hash of the task or of the previous-output reference, not of the prompt sent (`service.go:778-793,870,936`); only plan review hashes the prompt itself (`service.go:1549`). The prompt text is not persisted. Memory selections and failures are recorded on the lineage (`internal/orchestration/domain/lineage.go:114-171`), and chat compaction emits a `CompactionEvent` (`compact_context/service.go:13-32`), but block-level provenance is not carried anywhere.
- Capability records (skills, MCP servers) travel out of band, not in the prompt. Native providers materialize them into their own configuration (`claude/materializer.go:23`, `codex/materializer.go:26`, `junie/materializer.go:27`); HTTP-only providers accept them but their materializers are no-ops and the providers never read them (`gemini/materializer.go:19-30`, `minimax/materializer.go:19-30`). The generic prompt materializer renders a block and discards it (`internal/orchestration/app/run_flow/materializer/generic.go:27-36`).
- `{{previous_output}}` has different meanings per step. `toMap` sets it to a reference with directions, not content (`previous_output.go:32-53`; `types.go:169`), yet the correction step overwrites it with the reviewer findings plus a distilled diff (`service.go:1937-1947`), and the shipped example templates use it as if it carried the approved plan text (`examples/claude-flow/plan.yaml:72,98`). The plan review step pastes the full plan output instead of a reference (`service.go:1587-1590`).

## Producer / consumer graph

```mermaid
flowchart TD
  U[User request or PDD task] --> TUI[TUI chat turn]
  U --> FLOW[run_flow step]
  TUI --> HIST["conversation history (last 20 messages)"]
  TUI --> SESS["provider session id"]
  HIST --> PROV[provider.Complete]
  SESS --> PROV
  FLOW --> TPL["renderPrompt(step template)"]
  PROJ[ProjectContextProvider] --> TPL
  MEM["RecallContextProvider (1200 -> 750/1000)"] --> TPL
  RAG[Recall: memory + worklog/lineage] --> MEM
  DOC[Tiered technical knowledge, unbounded] --> MEM
  PREV[PreviousOutputRef or correction content] --> TPL
  LENS[Lens mandate] --> TPL
  CAP[Capability records] --> MAT["provider-native materialization"]
  MAT --> PROV
  TPL --> PROV
  PROV --> SR["StepRecord: PromptHash, tokens, cost"]
  SR --> LIN[(Lineage store)]
```

| Source | Producer | Consumer | Bound at this base |
|---|---|---|---|
| Task text | `RunFlowRequest.Task` / chat input | `{{task}}` (`types.go:168`) | Unbounded |
| Step template | `FlowSpec.Steps[].PromptTemplate` (`flow.go:29-37`) | `renderPrompt` (`service.go:2260-2269`) | Unbounded |
| Project profile | `ProjectContextProvider` (`project/adapters/orchestrator/project_context.go:39-63`) | Prepend in orchestrator/planner/initial design (`service.go:1241-1246,1306-1314`; `initial_design.go:97`) | Unbounded |
| Retrieved memory | `RecallContextProvider` (`run_flow/port.go:78-86`) | `{{retrieved_context}}` or prepend (`service.go:394-455`) | 1200 port, capped to 750 memory / 1000 total (`main.go:149-151,226-227`) |
| Tiered technical knowledge | `docretriever.CompositeContextRetriever` (`composite.go:47-76`) | Appended to recall context (`main.go:171-187`) | Unbounded |
| Previous output | `PreviousOutputRef` (`previous_output.go:32-53`) | `{{previous_output}}` (`types.go:169`) | Directions only; unbounded text |
| Previous implementer output | `lineage.Last().Output` | Correction `{{previous_diff}}` and `distill.DiffOutput` (`service.go:1926,1940`) | Raw unbounded; distilled 200 lines/file |
| Reviewer findings | `aggregateReviewerFeedback` (`service.go:2112-2123`) | Correction `{{previous_output}}` (`service.go:1937-1947`) | Unbounded |
| Plan output | Planner response | Plan review prompt (`service.go:1587-1590`) | Unbounded |
| Lens mandate | Lens definition | Prepended (`review_lenses.go:78-84,134-141`) | Unbounded |
| Capability records | Governance catalog + profile resolution | Provider materializers | Provider-specific |
| Chat history | `setupConversations` SQLite adapter (`cmd/pandorx/setup_chat.go:129-238`) | TUI replay (`chat_conversation.go:65-84`) | 20 messages |
| Provider session | Provider response | Persisted per chat session; reused by Claude/Codex | Provider-owned |
| Compaction summary | `compact_context.summarize` (`service.go:220-231`) | Persisted as a system message (unwired) | 80 chars per source message |

## Precedence and provenance

Order inside the final prompt string, first to last:

| Role | 1 | 2 | 3 | 4 | 5 |
|---|---|---|---|---|---|
| Orchestrator | Project profile | Memory block | Rendered template | Orchestrator guidance | Plan verification instructions |
| Planner | Project profile | Memory block | Rendered template | Plan verification instructions | — |
| Implementer | Memory block | Rendered template | Verification evidence instructions | — | — |
| Correction | Memory block | Rendered template (findings + diff + reference in `previous_output`) | Verification evidence instructions | — | — |
| Reviewer (lens) | Lens mandate | Rendered template | Plan reference (specs lens) | — | — |
| Delegated work | Memory block | `delegatePrompt` (role description, task, ticket path, context file pointers) | — | — | — |
| TUI chat | Conversational prompt | Capability sentence | History as separate messages | — | — |

Template variables and their provenance:

| Variable | Producer | Default when absent | Override |
|---|---|---|---|
| `task` | `RunFlowRequest.Task` | — | `types.go:168` |
| `previous_output` | `PreviousOutputRef.Render()` | Empty when no parent | Correction replaces it with findings + distilled diff + reference (`service.go:1937-1947`) |
| `plan_feedback` | Planner render context | `""` | `service.go:767-768`; `types.go:170-172` |
| `lens`, `lens_mandate` | Reviewer lens | Unset outside reviewer | `types.go:173-178`; `review_lenses.go:78-84` |
| `project_profile` | `ProjectContextProvider` | Unset when empty | `types.go:179-181` |
| `retrieved_context` | Memory pre-hook | `""` | `types.go:186`; correction re-sets it after the hook (`service.go:1952`) |
| `work`, `change` | Delegated run | — | `run_delegated.go:448-455,968-1002` |
| `previous_diff` | Previous implementer output | — | Correction only, raw (`service.go:1940`) |

Durable provenance at this base is per step, not per block: `StepRecord` keeps provider/model, `PromptHash`, output hash, token/cost with measured flags and findings (`receipt.go:87-121`), and `Lineage` keeps memory recall events (`lineage.go:114-171`). There is no manifest that lists the blocks a prompt was made of, their sources or their versions.

## Budget map

Budgets are of six different kinds and no single owner enforces them.

| Kind | Budget | Value / default | Applied at | Scope | Measured or estimated |
|---|---|---|---|---|---|
| Injection cap | Memory context per step | 1200 (`run_flow/port.go:86`) | `applyMemoryPreHook` (`service.go:399`) | Per flow step | Heuristic estimate |
| Injection cap | Memory recall / total | 750 / 1000 (`cmd/pandorx/main.go:149-151`) | `memoryContextRetriever.RecallContext` (`main.go:226-227`) | Per recall call | Heuristic estimate |
| Candidate cap | Recall / FTS / search results | 50 / 50 / 5 (`recall/service.go:80-81`; `main.go:230`; `project/app/search/memory_search.go:12`; `search/engine.go:157-162`) | Recall selection | Per query | Count |
| Replay cap | Chat history | 20 messages (`tui/chat_conversation.go:42`) | `conversationHistory` | Per orchestrator turn without session | Message count, not tokens |
| Trigger | Chat compaction | 70% of model window (`governance/domain/config.go:42-44`; `compact_context/service.go:55-63`) | `maybeCompact` (`send_message/service.go:154-174`) | Per chat session (unwired) | Provider counts if present, else `len/4` |
| Declared window | Model context | Catalog `MaxContextTokens` (`governance/domain/config.go:56-60`; entries at 128k, 200k, 1M) | `resolveMaxContextTokens` (`send_message/service.go:136-148`) | Per session | Declared |
| Post-hoc gate | Flow tokens / cost | `FlowSpec.MaxTokens`, `MaxCostUSD` (`flow.go:43-44`) | Correction loop only (`service.go:1026-1033`; `gates/token_budget_gate.go:26-58`) | Per lineage | Measured when reported; unmeasured skipped |
| Post-hoc gate | Correction changed lines | 200 default (`shared/domain/state.go:139`), overridable (`run_flow/types.go:56-58`; `delegate/service.go:513-517`) | `service.go:651-654,1020-1025,1099-1104`; `run_delegated.go:241-245,555` | Per lineage | Provider `CountChangedLines` estimate |
| Post-hoc gate | Workspace diff | 400 default or plan-declared (`gates/diff_budget_gate.go:15`) | `verifyDiffBudgetGate` (`service.go:147-170,992-994`; `run_delegated.go:196-208,419-485`) | Per workspace diff before review | Measured git diff |
| Truncation | Correction diff | 200 lines per file (`service.go:1926`; `distill.go:49-93`) | Correction prompt | Per file | Truncated with visible marker |
| Truncation | Trace span payload | 16 KiB (`trace/spans.go:32-33,95-120`) | `NormalizeSpan` | Persisted observability | Truncated with flag |
| Truncation | UI snippets | 280 chars (`send_message/service.go:404-408`); 80 chars per message (`compact_context/service.go:224-228`) | Acknowledgement / summary | Display | — |
| Estimator | Token count | Four estimators listed in Findings | Recall, builder, compaction, gate | Varies | Mixed |

## Risks

- **R1 — Inactive machinery reads as active capability.** Cache-aware prompt assembly and deterministic compaction exist, are tested, and have no production consumer. A future change can assume the system already compacts or caches when it does not.
- **R2 — Silent loss in compaction.** The summary keeps only role and the first 80 characters of each dropped message, drops message IDs and lineage, and is not re-checked against the budget after replacement (`compact_context/service.go:166-231`). The anchor heuristic can also keep many messages, so compaction does not guarantee a smaller prompt.
- **R3 — Budget bypass outside the memory section.** Tiered knowledge is appended after the 750/1000 caps (`main.go:171-187`), and the correction prompt carries the raw previous output through `{{previous_diff}}` in addition to the distilled diff (`service.go:1926-1940`).
- **R4 — Post-hoc and partial enforcement.** Token/cost is checked only in the correction loop (`service.go:1026-1033`); the diff gate runs only before review; the chat compaction trigger counts stored history but not the new request or system prompt (`compact_context/service.go:42-52,78-87`).
- **R5 — Estimator drift.** Recall counts with `HeuristicCounter`, compaction with `len/4`, and the gate with provider counts. The same prompt has different token numbers depending on the layer.
- **R6 — Placeholder leakage.** Unknown or unset template variables survive rendering (`service.go:2260-2269`; `types.go:173-181`).
- **R7 — Overloaded variable names.** `previous_output` means a reference in most steps, findings in correction, and content in the shipped examples.
- **R8 — Capability drop for HTTP-only providers.** Skills/MCP records are accepted and silently not materialized by Gemini/MiniMax, and the generic prompt materializer discards its block (`materializer/generic.go:27-36`).
- **R9 — Provenance cannot reconstruct a prompt.** `PromptHash` usually hashes the task or reference, not the prompt (`service.go:870,936` vs `1549`), and prompt text is not stored.
- **R10 — Per-step project profile read.** The comment says the profile is read once per run (`service.go:828-831`), but `projectContextText` is called on each loop iteration at `831`; it is a repeated DB read, not a cached value.

## Existing tests to consult

These are source-level coverage references only; A42.1 did not run tests.

- `internal/context_mgmt/app/prompt/builder_test.go`, `internal/context_mgmt/app/compaction/compactor_test.go`, `internal/context_mgmt/domain/types_test.go`: block assembly, breakpoint metadata, distillation and budget types.
- `internal/chat/app/compact_context/service_test.go`, `strategy_test.go`: threshold, anchors, sliding window, manual compaction, fallback safety.
- `internal/chat/app/send_message/service_test.go`: recall injection, notices, manual and automatic compaction.
- `internal/project/app/recall/service_test.go`: filtering, MMR diversity, token budget, non-fatal search errors.
- `internal/orchestration/app/run_flow/memory_hooks_test.go`, `planner_retrieval_context_test.go`, `run_flow_project_context_test.go`, `previous_output_test.go`, `render_by_reference_probe_test.go`, `correction_budget_unit_probe_test.go`, `run_flow_test.go`: memory pre/post hooks, project profile, by-reference prompts, correction budget unit.
- `internal/orchestration/adapters/tui/chat_test.go`: `TestConversationalTurnAsksTheOrchestratorWithTheHistoryAndTheSession`, `TestConversationHistoryIsBounded`, `TestConversationHistoryLimitIsAParameter`.
- `internal/orchestration/app/run_flow/port_test.go`: `TestProviderRequestCarriesSessionAndHistory`.

## Follow-up decision

- **A42.2 is confirmed.** A versioned context-package manifest is justified because sources and precedence are scattered across role functions, provenance is per step and cannot reconstruct a prompt, and three schema identifiers already exist without a consumer (`pandorx.prompt/v1` at `builder.go:9`, `pandorx.compaction/v1` at `compactor.go:10`, `pandorx.context_mgmt/v1` at `types.go:8`). Its declared dependency A36.1 belongs to epic [#70](https://github.com/yan2005dris-afk/pandorx-harness/issues/70) and has no created issue yet. A42.2 must decide whether the existing `context_mgmt` pieces are wired or retired; this audit does not decide it.
- **A43.1 is confirmed and partially fed.** Epic [#77](https://github.com/yan2005dris-afk/pandorx-harness/issues/77) needs an audit of resource limits and budgets. The budget map above covers the context/token side and classifies each value as measured, estimated or declared. A43.1 still has to cover process- and project-level resources (worker concurrency, queue, leases, admission) and should reuse this table rather than re-audit prompts.
- **Not confirmed by this audit:** any implementation work on cache breakpoints, compaction wiring or a unified budget owner. No production consumer exists for the first two, and the budget map shows scopes that do not share an owner. Any such work needs its own approved PDD.

## Limits

- This is a code and test-source audit; tests, providers and runtime processes were not started, and no token counts were measured.
- `pandorx code lookup PromptBuilder` returned `count: 0` and `pandorx code navigate references` returned `status: disabled`; the audit expanded through `pandorx code outline`, repository-wide search and direct source reads.
- `pandorx memory search` was unavailable in this worktree because the project database was not initialized; no prior decision was consulted.
- The effective size of any prompt was not measured. All budget values above are code constants or declarations, not observations.
