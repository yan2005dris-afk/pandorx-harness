# ADR 0044: Provider capabilities are declared, verified and additive

- **Status:** Proposed (for human approval; no implementation)
- **Date:** 2026-12-18
- **Deciders:** Pandorx project owner
- **Work item:** `provider-capabilities-a41` (A41.1/A41.2, epic #75)
- **Related:** [ADR 0002](0002-skills-and-mcp.md), [ADR 0003](0003-claude-capability-materialization.md), [ADR 0012](0012-external-agent-registry-and-detection.md), [ADR 0015](0015-delegation-mcp-server-and-global-catalog.md), [ADR 0034](0034-context-package-manifest.md), [ADR 0035](0035-nested-delegation-governance.md), [ADR 0040](0040-execution-run-authorization.md); [A41 audit](../architecture/provider-capabilities-a41.md), A42, A45
- **Extends:** the external-agent registry of ADR 0012 with the optional behaviors an adapter implements; does not change authorization (ADR 0040).

## Context

The code answers "what can this provider do?" in three vocabularies that do not
share a table: `ProviderCapabilitySet` with three flags
(`internal/orchestration/app/run_flow/port.go:139-164`), the static
`ProviderDescriptor` of the governance registry
(`internal/governance/domain/provider_registry.go:6-23,45-148`), and ad-hoc
checks such as `WorkspaceReader` (`port.go:118-137`), the `"spawn_agent"`
string (`internal/orchestration/app/native_fallback/service.go:32-34`) and the
model-listing switch
(`internal/orchestration/adapters/modelcatalog/modelcatalog.go:143-161`).

The declarations exist and requirements are validated against them, but not
against behavior. Four adapters declare something other than what their code
does: Antigravity resumes sessions without declaring it
(`antigravity/antigravity_session_test.go:14-65`), Ollama declares live output
without ever writing `req.LiveWriter` (`ollama/ollama.go:205,242`), and Gemini
and MiniMax declare capability records while their materializers are documented
no-ops (`gemini/materializer.go:11-30`; `minimax/materializer.go:11-30`). The
table test enshrines those claims instead of detecting them
(`provider_capabilities_test.go:19-42`). In parallel, availability and
credential answers are duplicated outside the registry
(`internal/governance/domain/catalog.go:140-153,190-203`), which contradicts it
for Codex.

## Decision

A capability is data an adapter declares and its behavior proves; the
vocabulary is closed, conservative when unknown and additive to extend.

### D1. Declared by the adapter, never inferred from the model name

The adapter that implements a behavior is the only one that declares it. A
model name is opaque: Antigravity offers Claude models and Junie serves models
prefixed `junie/`, so classifying by family or name would route to the wrong
adapter. Where a prefix is used (the CLI alias) it is a provider id plus an
explicit separator, never a heuristic over model ids; model to provider is the
exact catalog entry
(`internal/orchestration/adapters/cli/delegation_composition.go:103-127`).

### D2. One source of truth per fact

The governance `ProviderDescriptor` owns static provider facts (identity, CLI
binary, credential key, transport, adapter availability) and
`ProviderCapabilitySet` owns optional runtime behaviors. A consumer derives
from them instead of keeping a parallel map: `RuntimeHasAdapter` delegates to
`HasFlowAdapter` and `CredentialFor` to the registry.

### D3. Unknown is not supported

An adapter that does not declare a capability lacks it, and a requirement over
it fails with a typed error naming the provider and the capability. The zero
value means "none": there is no fail-open path, and a provider pandorx does not
know has no capability.

### D4. The vocabulary is closed and additive

Capability names live in one descriptor table: name, typed field and getter.
Adding one is a new field defaulting to false plus one row; existing consumers
keep compiling and working. Removing or renaming is breaking and needs a new
name, and no capability is implied by another.

### D5. The capability set describes the adapter, not the model

The model catalog keeps identity, price, context and display metadata
(`internal/governance/domain/config.go:47-63`). Per-model capabilities are not
duplicated there; if a consumer ever needs one it is an additive field with an
unknown default. Prompt assembly and context budgets stay with A42/ADR 0034.

### D6. A declaration must match behavior

If an adapter supports a behavior it declares it; if it declares it, it
materializes the records into provider-readable configuration or returns a
documented typed error instead of silently dropping skills, MCP servers or the
tool allowlist. A conformance test per capability proves each declared true and
false from observable behavior, not from a literal table.

### D7. Requirements select a safe path; they do not authorize

A required capability is an input to dispatch (Job, `FrozenConfig`, flow
request). It may reject a provider or choose a declared alternative, and never
widens permissions: the delegation policy and role guard remain the boundary
(ADR 0032/0040). When a capability is absent, the documented alternative is
replay/history instead of a provider session, or a fallback candidate that also
satisfies it.

### D8. Session continuity is consumed, not just declared

The run engine decides resume versus replay from `SessionContinuity`: without
it an adapter receives history and no session id; with it, the session (and it
may ignore history). Antigravity's declaration is corrected first.

### D9. Governance

No code closes issues; #75 stays open until a human closes it, and no MCP
surface is added.

## Consequences

- A wrong declaration becomes a failing conformance test instead of a runtime
  surprise; Antigravity becomes eligible for session-continuity jobs and
  Ollama's `--live` warns truthfully.
- Gemini and MiniMax lose a capability they do not implement: a profile with
  MCP servers on them is rejected or explicitly degraded, not silently ignored.
- Adding a capability touches one table row plus its adapter, not every
  consumer, and `RuntimeHasAdapter`/`CredentialFor` stop disagreeing with the
  registry.

## Alternatives considered

1. **Infer capabilities from model names or families.** Rejected: a model can
   be served by more than one adapter, so inference misroutes.
2. **Probe each CLI at startup.** Rejected: cost, side effects and
   non-deterministic answers; a compiled declaration is testable.
3. **Treat the zero value as unknown and fail open.** Rejected: a missing
   capability would silently run on an adapter that cannot support it.
4. **Persist the declared set in `FrozenConfig`.** Rejected: it changes
   `ConfigHash` and breaks resume of lineages in flight (A36/ADR 0040).
5. **A per-model capability matrix now.** Rejected: no consumer needs it and it
   duplicates A42's context budget; **redefining `CapabilityRecords` as "accepts
   records"** is rejected because acceptance is not materialization.

## Sources

- `docs/architecture/provider-capabilities-a41.md`
- `internal/orchestration/app/run_flow/{port.go,capability_requirements.go,explicit_failover_strategy.go}`; `internal/orchestration/adapters/providers/*/{capabilities.go,materializer.go}`; `internal/orchestration/adapters/{cli/cli_run.go,modelcatalog/modelcatalog.go}`; `internal/orchestration/app/delegate/service.go`; `internal/governance/domain/{catalog.go,provider_registry.go,config.go,scheduling.go}`; ADR 0002, 0003, 0012, 0015, 0034, 0035, 0040
