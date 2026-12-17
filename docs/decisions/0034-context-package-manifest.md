# ADR 0034: The Context Package Manifest Owns Prompt Composition, Provenance and Budgets

- **Status:** Accepted
- **Date:** 2026-12-17
- **Deciders:** Pandorx project owner
- **Work item:** `context-package-audit-a42` (A42.2)
- **Related:** A42.1 audit (`docs/architecture/context-package-a42.md`); A36.1 ExecutionRun (epic #70); A43.1 resource limits (epic #77); A44 prompt provenance

---

## Context

The A42.1 audit (`docs/architecture/context-package-a42.md`) found that the context sent to a model is assembled by several unrelated paths, and that no single component can answer what a prompt was made of, in which order, under which budget, or with which provenance.

The facts this decision builds on:

- Flow prompts are concatenated per role inside `internal/orchestration/app/run_flow/service.go` (orchestrator `1209-1276`, planner `1278-1355`, implementer `1733-1823`, correction `1900-2011`) and `review_lenses.go:36-141`. There is no shared assembler and no block model.
- Source precedence is positional and differs by role (`service.go:1231-1246,1302-1314,1756-1764,1951-1959`; `review_lenses.go:78-84,134-141`). Text is never replaced, so "precedence" is really concatenation order plus ad-hoc substring de-duplication (`service.go:444-455`; `review_lenses.go:134-141`).
- `{{previous_output}}` is a reference in most steps (`previous_output.go:32-53`; `types.go:131-169`), reviewer findings plus a distilled diff in correction (`service.go:1926-1947`), and plan content in the shipped examples (`examples/claude-flow/plan.yaml:72,98`).
- Unknown template variables survive rendering literally (`service.go:2258-2269`; `types.go:162-188`).
- Provenance is per step, not per block: `StepRecord` keeps `PromptHash`, output hash, token/cost with measured flags and findings (`internal/orchestration/domain/receipt.go:87-121`), but `PromptHash` is usually the hash of the task or of the previous-output reference, not of the prompt sent (`service.go:778-793,870,936`); only plan review hashes its own prompt (`service.go:1549`). Prompt text is not persisted.
- Budgets have no single owner and use four incompatible token estimators (audit, "Budget map"). Memory is capped at 750/1000 tokens (`cmd/pandorx/main.go:148-151,222-241`; `run_flow/port.go:85-86`), while tiered technical knowledge is appended afterwards with no token check (`cmd/pandorx/main.go:171-187`; `internal/orchestration/adapters/docretriever/composite.go:47-76`).
- Three schema identifiers exist without a production consumer: `pandorx.prompt/v1` (`internal/context_mgmt/app/prompt/builder.go:9`), `pandorx.compaction/v1` (`internal/context_mgmt/app/compaction/compactor.go:10`) and `pandorx.context_mgmt/v1` (`internal/context_mgmt/domain/types.go:8`).

This is a definition unit. It decides the contract and the migration criteria; it does not implement the manifest, does not wire or retire `context_mgmt/app/*`, and does not touch chat compaction. The wiring or retirement of `context_mgmt/app/prompt` and `context_mgmt/app/compaction` is decided in a separate unit.

## Decision

### 1. One versioned envelope for the live path

The manifest is a new artifact, `pandorx.context_package/v1`, owned by the orchestration boundary that prepares a provider call: `run_flow` for flow steps, and the TUI conversation adapter for chat turns when that producer adopts it. It is not a `context_mgmt` artifact.

A context package is the complete, ordered description of one provider call: the prompt text as blocks, the replayed history messages when the provider needs them, the provider session reference when it resumes one, the variables resolved into the prompt, the budget plan applied to each block and to the package, and the provenance of every block.

The manifest is metadata. It records ids, hashes, byte and token counts, and stable references. It does not store raw memory, file contents, provider session contents or secrets. Content stays in the prompt and in the lineage store.

A42.2 fixes the contract for flow steps. The chat producer appears in the role table because it already composes context, but its adoption of the manifest, like its compaction, belongs to a separate unit.

The envelope (illustrative and abridged; values are examples):

```json
{
  "schema": "pandorx.context_package/v1",
  "package_id": "sha256:1d0c...",
  "created_at": "2026-12-17T00:00:00Z",
  "producer": {
    "surface": "flow",
    "role": "implementer",
    "step_id": "step-01J...",
    "parent_step_id": "step-01H...",
    "lineage_id": "lin-01F...",
    "execution_run_id": null,
    "attempt_id": null,
    "task_revision_hash": "sha256:9a31...",
    "provider": "claude",
    "model": "claude-sonnet-4-5"
  },
  "counter": {"id": "heuristic", "version": "v1"},
  "window": {
    "max_tokens": 200000,
    "source": "catalog",
    "output_reserve": 8192,
    "safety_margin": 1024,
    "package_budget": 190784
  },
  "precedence": ["memory", "technical_knowledge", "step_template", "verification_evidence"],
  "budget_plan": [
    {"id": "memory.recall", "kind": "injection", "limit": 750, "unit": "tokens", "scope": "per_package", "applied_at": "recall.memory", "class": "estimated", "origin": "policy"},
    {"id": "memory.total", "kind": "injection", "limit": 1000, "unit": "tokens", "scope": "per_package", "applied_at": "recall.total", "class": "estimated", "origin": "policy"},
    {"id": "knowledge.total", "kind": "injection", "limit": 1000, "unit": "tokens", "scope": "per_package", "applied_at": "docretriever.knowledge", "class": "estimated", "origin": "policy"},
    {"id": "package.total", "kind": "package", "limit": 190784, "unit": "tokens", "scope": "per_call", "applied_at": "package.assemble", "class": "estimated", "origin": "catalog"}
  ],
  "blocks": [
    {
      "id": "b01",
      "kind": "memory",
      "channel": "prompt",
      "position": 0,
      "source": {"owner": "recall", "ref": "RecallContextProvider", "origin": "lineage:lin-01F.../memory-recall"},
      "tokens": 742,
      "budgets": [
        {"id": "memory.recall", "used": 742, "remaining": 8},
        {"id": "memory.total", "used": 742, "remaining": 258}
      ],
      "truncation": {"truncated": false},
      "hash": "sha256:...",
      "bytes": 3021
    },
    {
      "id": "b02",
      "kind": "technical_knowledge",
      "channel": "prompt",
      "position": 1,
      "source": {"owner": "docretriever", "ref": "TieredService", "origin": "tier:context7"},
      "tokens": 1000,
      "budgets": [{"id": "knowledge.total", "used": 1000, "remaining": 0}],
      "truncation": {"truncated": true, "policy": "section", "dropped_tokens": 412, "marker": "[technical knowledge truncated]"},
      "hash": "sha256:...",
      "bytes": 4100
    },
    {
      "id": "b03",
      "kind": "step_template",
      "channel": "prompt",
      "position": 2,
      "source": {"owner": "run_flow", "ref": "StepSpec.PromptTemplate", "origin": "flow:implement-feature/step-2"},
      "tokens": 1800,
      "budgets": [],
      "truncation": {"truncated": false},
      "hash": "sha256:...",
      "bytes": 7200
    }
  ],
  "variables": [
    {"name": "task", "mode": "text", "source": "RunFlowRequest.Task", "state": "resolved", "hash": "sha256:...", "bytes": 180, "attributed_tokens": 45, "counted_in": "b03"},
    {"name": "previous_output", "mode": "reference", "source": "PreviousOutputRef", "state": "resolved", "hash": "sha256:...", "bytes": 240, "attributed_tokens": 61, "counted_in": "b03"},
    {"name": "retrieved_context", "mode": "text", "source": "applyMemoryPreHook", "state": "resolved", "hash": "sha256:...", "bytes": 3021, "attributed_tokens": 742, "counted_in": "b01"}
  ],
  "totals": {"estimated_tokens": 3542, "package_budget": 190784, "over_budget": false, "dropped": []},
  "reported": {"tokens_in": 3590, "source": "provider"},
  "warnings": [],
  "degraded": false,
  "prompt_hash": "sha256:..."
}
```

Versioning rules:

- `v1` readers ignore unknown fields and preserve unknown enum values. Adding an optional field, a block kind, a budget id or a role is a `v1` change.
- Removing or renaming a field, changing the meaning of an existing field or mode, or changing the reconstruction rule requires `v2`.
- The token-counter identity and version are part of the package identity. A different estimator is a new counter version, not a new manifest version.
- `package_id` is the SHA-256 of the canonical JSON of the manifest with `package_id`, `created_at`, `reported`, `warnings` and `degraded` removed, so identical inputs produce the same id.
- `prompt_hash` is the SHA-256 of the exact prompt bytes (the concatenation of prompt-channel blocks), separately from `package_id`.

### 2. Blocks, variables and the reconstruction invariant

Every piece of context is a block. A block has an `id`, a `kind`, a `channel` (`prompt`, `messages` or `session`), a `position` inside its channel, a `source`, a token count, the `budgets` it charges (possibly none), a truncation record, a content `hash` and a byte length. History turns are `messages` blocks; a resumed provider session is a `session` block with the provider's opaque id, never its contents.

A package has exactly one `producer.role`. Blocks inherit that role as their provenance and do not repeat it; the role is part of the package identity, not of each block.

Template variables are not blocks. A variable is a provenance entry attached to the block that carries it: `name`, `mode`, `source`, `state`, content `hash`, byte length, attributed tokens and `counted_in` (the block id). This keeps a substituted value from being counted twice, once as a variable and once as part of the rendered template.

The contract has five invariants:

1. **Completeness.** Every byte of the prompt belongs to exactly one prompt block. Concatenating prompt blocks in `position` order with the recorded separators yields the exact prompt, and its SHA-256 equals `prompt_hash`. `messages` blocks concatenate to the exact history list.
2. **Uniqueness.** Each `(kind, source.ref)` appears at most once per package; each budget id is applied at most once per purpose; each variable has exactly one `counted_in`.
3. **Determinism.** Identical inputs, counter and budget plan produce the same `package_id`.
4. **No content.** The manifest contains ids, hashes, lengths and counts, never memory text, file contents, session contents or secrets.
5. **Closure.** No provider call carries context outside its manifest. In the target contract a `ProviderRequest` without a package is invalid.

### 3. One global precedence rank; each role selects a subset

Precedence stops being positional per role. There is one global rank, and every role declares an ordered subset of it. No role can add a slot or reorder two slots.

| Rank | Slot | Producer today |
|---|---|---|
| 1 | `role_instructions` | Chat conversational prompt |
| 2 | `role_mandate` | Lens mandate (`review_lenses.go:134-141`) |
| 3 | `project_profile` | `ProjectContextProvider` |
| 4 | `memory` | Recall pre-hook (`service.go:388-442`) |
| 5 | `technical_knowledge` | Tiered knowledge (`composite.go:47-76`) |
| 6 | `step_template` | Rendered `StepSpec.PromptTemplate` |
| 7 | `verification_evidence` | `VerificationEvidenceInstructions` |
| 8 | `orchestrator_guidance` | `orchestratorGuidance` (`service.go:1234`) |
| 9 | `plan_verification` | `PlanVerificationInstructions` (`service.go:1235-1237,1305`) |
| 10 | `plan_reference` | Plan reference for the specs lens (`review_lenses.go:82-84`) |
| 11 | `capability_sentence` | Chat capability sentence |
| 12 | `history` | Bounded chat replay (`chat_conversation.go:37-84`) |
| 13 | `provider_session` | Provider-owned session id |

The numbers in each role row are the ranks from the table above; each row is a subsequence of the global rank.

| Role | Slots, in order |
|---|---|
| `orchestrator` | 3, 4, 5, 6, 8, 9 |
| `planner` | 3, 4, 5, 6, 9 |
| `plan_review` | 6 (the plan is a variable inside the template) |
| `implementer` | 4, 5, 6, 7 |
| `correction` | 4, 5, 6, 7 |
| `reviewer` | 2, 6, 10 |
| `delegated` | 4, 5, 6 |
| `chat` | 1, 11, 12, 13 |

Every current order is already a subsequence of this rank, so the migration preserves the order of every role. What changes is that the order becomes declared data instead of the accident of which function prepends first.

Placement is unique. When a template references a source that also has a slot, the template placement wins and the slot is suppressed. This generalizes today's memory substring check (`service.go:444-455`) and lens-mandate check (`review_lenses.go:134-141`) to every slot, and replaces substring matching with declared variable presence. The manifest records `placement: template`, `slot` or `suppressed`.

### 4. `{{previous_output}}` is a reference; placeholders are typed

`previous_output` means one thing in every role: the reference directions rendered by `PreviousOutputRef` (`previous_output.go:27-53`), or the empty string when there is no previous step. It never carries content.

Content has explicit names, declared in a variable registry:

| Variable | Mode | Producer | Availability |
|---|---|---|---|
| `task` | text | `RunFlowRequest.Task` | required |
| `previous_output` | reference | `PreviousOutputRef.Render()` | optional |
| `previous_diff` | diff | Distilled previous implementer output | correction |
| `reviewer_findings` | findings | `aggregateReviewerFeedback` | correction |
| `plan_output` | plan | Planner output | plan review |
| `plan_feedback` | text | Plan decision | optional |
| `retrieved_context` | text | Memory pre-hook | optional |
| `project_profile` | text | `ProjectContextProvider` | optional |
| `lens`, `lens_mandate` | text | Reviewer lens | reviewer |
| `work`, `change` | text | Delegated run | delegated |

The correction prompt keeps the same content during migration through a `correction_context` compatibility variable (`mode: composite_legacy`, made of findings, diff and reference). It is removed once the shipped correction templates use `{{reviewer_findings}}` and `{{previous_diff}}`.

Placeholder rules:

- A known variable with no value: required variables fail with `ErrMissingTemplateVariable`; optional variables render as the empty string, never as the literal placeholder.
- An unknown variable: in the target, `ErrUnknownTemplateVariable`. During the compatibility window it stays literal (today's behavior), is recorded as `state: unresolved_unknown`, adds a warning and marks the package `degraded: true`.
- A known variable used outside its role fails with `ErrVariableNotAvailableForRole`.
- Substitution is one pass over the template. Placeholders inside injected values (task text, memory, findings) are not expanded, so a memory entry cannot inject a variable.

### 5. One budget owner; producers apply, the assembler verifies

The assembler owns the budget plan and the package total. A source owns the application of its own injection budget and reports usage. The manifest records the owner, the application point and the result.

Budgets are classified by purpose, and each purpose counts once:

| Purpose | Who counts | Recorded as |
|---|---|---|
| Selection | Source (recall, search) | Candidate counts; never the package size |
| Injection cap | Source block producer | Block `tokens` and the charged `budgets` (`id`, `used`, `remaining`) |
| Package total | Assembler, once, on the exact prompt | `totals.estimated_tokens` |
| Reported | Provider | `reported.tokens_in`, never used for enforcement |
| Post-hoc gate | Gates (tokens, cost, lines, diff) | Outside the manifest; A43.1 owns them |

When the model window is unknown, `window.package_budget` and the `package.total` limit are `null` and the manifest records `window.source: unknown`; the per-block caps still apply and A43.1 decides whether an unknown window is acceptable for a run.

Double counting is prevented because a source is retrieved once and appears once, a variable is attributed to exactly one block, and the package total is the count of the exact prompt once, not the sum of block estimates. Estimator drift (R5) is prevented because one counter, identified by id and version, produces every count in the package.

Bypass is prevented because the assembler builds the prompt: role functions return blocks, not strings; there is no `prompt +=` outside the assembler; and the reconstruction invariant fails closed when the manifest does not explain the prompt. The manifest is the only path to `ProviderRequest`.

When a package exceeds its total budget, the assembler drops in a declared order and records each drop with block id, hash and reason: `technical_knowledge`, then the memory tail, then optional payload extras, then the oldest history. Required blocks (`task`, `step_template`, `role_mandate`, `previous_output` reference) are never dropped: if they alone exceed the budget, assembly fails with `ErrContextPackageOverBudget`.

### 6. Technical knowledge has its own cap

Tiered technical knowledge gets a named cap of **1000 tokens per package** (`knowledge.total`), separate from memory:

- `memory.total` stays at 1000 (750 memory plus the worklog/lineage remainder), unchanged.
- `knowledge.total` is 1000, default and configurable per flow or run through the budget plan, never unbounded.
- The point of application is the knowledge producer, `docretriever.CompositeContextRetriever.RetrieveContext` (`composite.go:47-76`), which receives the limit from the budget plan instead of reading a hidden constant. It truncates at section boundaries (a docs block or one community finding), appends a visible marker, and reports `used`, `truncated` and `dropped_tokens` to the manifest.
- The assembler verifies the returned block against the cap and records it as charged to the `knowledge.total` budget.

Rejected alternatives: leaving it unbounded; capping it at the provider window (too late and provider-specific); charging it to the memory budget (it would starve memory or silently drop knowledge); enforcing it only at a post-hoc gate (the prompt is already sent).

### 7. Relationship with the existing schemas

- **`pandorx.prompt/v1`** (`builder.go:9`) describes an assembled prompt with static/dynamic blocks and cache metadata. It is not extended and not renamed. `pandorx.context_package/v1` supersedes it as the provenance contract of the live path. The builder stays an unwired internal artifact; if it is ever wired, it must emit a context package and its cache breakpoint can become an optional `v1` field. Whether to wire or retire it is a separate unit.
- **`pandorx.compaction/v1`** (`compactor.go:10`) describes a transformation (context items in, distilled context out), not a package. It remains orthogonal. If compaction is wired later, its output enters a package as a block of kind `compaction_summary` whose `origin` references the compaction artifact or event; the package does not embed compaction internals. Chat compaction is outside this decision.
- **`pandorx.context_mgmt/v1`** (`types.go:8`) is domain vocabulary. The manifest reuses the `Budget` shape (`allocated`, `used`, `reserve`) for budget entries and the `TokenCounter` interface as its counting contract. It does not reuse `ContextWindow.Threshold`: the 70% threshold is a compaction trigger, not a hard assembly budget. The schema id stays a domain artifact id; the manifest is a different artifact.

No schema is renamed or retired by this ADR.

### 8. Compatibility and migration

The migration preserves behavior first and changes it only in declared steps:

| Step | Change | Prompt behavior |
|---|---|---|
| M0 (this ADR) | Contract, schema and criteria | None; no code |
| M1 shadow | Role functions emit blocks; the assembler joins them exactly as today and writes the manifest | Byte-identical golden prompts for orchestrator, planner, implementer, correction, reviewer, delegated and chat |
| M2 declarative precedence | The global rank replaces positional concatenation and substring de-duplication | Byte-identical golden prompts |
| M3 budget owner | Hidden `min()` caps move into the budget plan; `knowledge.total` applies; total budget and drop order are enforced | Declared change: knowledge truncates at 1000 tokens |
| M4 strict | Typed placeholders enforced; `previous_output` reference-only; explicit `reviewer_findings` and `previous_diff` | Declared change: correction template migration; unknown placeholders fail |

What is kept from the current path: the final prompt bytes through M2, the provider request shape, `StepRecord` fields and history, the post-hoc gates, the memory selection algorithm, the variable names that already exist (`task`, `retrieved_context`, `project_profile`, `lens`, `lens_mandate`, `previous_diff`, `plan_feedback`), and the `context_mgmt` domain types.

The compatibility window lasts until the shipped flow templates in `examples/` and the built-in flows use the explicit variables; the implementing unit tracks it. During the window, legacy mode is opt-in per flow and the manifest records `degraded: true` whenever it is used.

### 9. Interface with A36.1, A43.1 and A44

**A36.1 ExecutionRun.** The manifest is an artifact of an *attempt*, not of a job or a task. It references `execution_run_id`, `attempt_id`, `step_id`, `parent_step_id`, `lineage_id` and `task_revision_hash` as opaque values and does not derive cardinalities. Until A36.1 exists, the execution fields are `null` and step/lineage are the only stable references. A36.1 must define that:

1. One attempt references exactly one package per provider call; a retry with unchanged context reuses it, a retry with changed context creates a new one and keeps the old.
2. The frozen run record or its identity includes the package hashes, so a run can be reproduced.
3. The frozen task revision is an input to the package (`task_revision_hash`), never resolved from mutable storage at dispatch.
4. Package persistence follows the attempt's lifecycle and is readable without the provider.

**A43.1 resource limits.** A43.1 consumes `budget_plan` and `totals` as the complete prompt-side inventory and does not re-audit prompt composition. It should:

1. Classify each budget as `hard` (assembly refuses), `recorded` (only recorded) or `external` (an outside limit), and decide which become hard limits.
2. Own the post-hoc gates (flow tokens/cost, changed lines, diff) and say whether they are hard or advisory.
3. Own non-prompt resources: workers, queue, leases and admission.
4. Decide the behavior when the model window is unknown and reconcile estimated against provider-reported counts.
5. Verify that no budget is enforced twice (assembler and gate) and that no source bypasses the plan.

**A44 prompt provenance.** This ADR registers a requirement; it does not fix it. `StepRecord.PromptHash` must become the manifest's `prompt_hash`, the hash of the whole prompt, for every step. Today it is usually the hash of the task or of the previous-output reference (`service.go:778-793,870,936`), and only plan review hashes its prompt (`service.go:1549`). A42.2 neither changes `BuildStepRecord` nor the persisted `PromptHash`.

### 10. Validation criteria for the implementing unit

- A golden fixture with fake sources and no secrets, covering at least an implementer package (every block kind), a correction package, a reviewer package and a chat package: exact prompt, exact history, and manifest JSON.
- Schema validation, reconstruction (`prompt_hash`), uniqueness (no slot or source twice), budget accounting (every token has one purpose, and `totals` is within budget or the drop list explains it), and a content check (manifest holds only ids, hashes, lengths and counts).
- Adapter preservation: prompt bytes identical to the base at M1 and M2 for the representative flows.
- `pandorx pdd validate plan pdd/progress/context-package-audit-a42.md --strict` passes.

## Consequences

- A prompt becomes reconstructible from its manifest plus the lineage store, and provenance exists per block instead of per step.
- Budgets get an owner, an application point and a recorded result. The knowledge block stops being unbounded.
- Precedence becomes data. A new source cannot be added to a role without a rank and a manifest entry.
- The manifest is one more per-call artifact to persist; it is bounded metadata, not a copy of the prompt.
- `context_mgmt/app/*` remains unwired. The decision to wire or retire it is still pending and is not taken here.
- Chat compaction remains unwired and is not addressed here.
- `StepRecord.PromptHash` remains what it is until A44.
- Legacy mode keeps literal placeholders and composite `previous_output` during the compatibility window, marked `degraded: true`.

## Alternatives Considered

1. **Extend `pandorx.prompt/v1` inside `context_mgmt` instead of a new manifest.** Rejected: the live path is `run_flow`, not `context_mgmt`; `prompt/v1` has no provenance, budget or truncation model and no production consumer.
2. **Keep precedence positional in each role function and derive the manifest afterwards.** Rejected: the manifest would describe whatever the functions did, not a contract, and a role could add a source silently.
3. **Keep `previous_output` polymorphic and record its mode per role.** Rejected: it preserves the overloaded variable (audit R7) and makes templates role-dependent; a reference is the only semantics that keeps the prompt bounded.
4. **Enforce budgets only at the post-hoc gate.** Rejected: the prompt is already sent; gates measure cost, not context size.
5. **Charge technical knowledge to the memory budget.** Rejected: it starves memory or drops knowledge silently; separate named caps stay observable.
6. **Keep literal unknown placeholders in every mode.** Rejected: it leaks template syntax to the model and hides typos; legacy mode is a migration window, not the target.
7. **Store block content in the manifest.** Rejected: it duplicates prompts, risks secrets in a metadata artifact and grows storage; hashes plus lineage references suffice.
8. **Block A42.2 until A36.1 exists.** Rejected: the manifest references nullable ids and proceeds; the dependency is an interface to define, not a reason to leave the contract undefined.

## Verification

- `pandorx pdd validate plan pdd/progress/context-package-audit-a42.md --strict` passes.
- The JSON example parses and the precedence tables are subsequences of the global rank.
- No production code changes: the diff is limited to `docs/decisions/0034-context-package-manifest.md`, `pdd/progress/context-package-audit-a42.md` and `pdd/tasks/context-package-audit-a42.md`.

## Sources

- `docs/architecture/context-package-a42.md` (A42.1 audit).
- Code references cited inline, at base `98f4c98`.
- Epic #76 (A42), epic #70 (A36) and epic #77 (A43).
