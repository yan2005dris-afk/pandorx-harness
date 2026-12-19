# ADR 0043: Versioned flow templates and pinned instances

- **Status:** Proposed (for human approval; no implementation)
- **Date:** 2026-12-18
- **Deciders:** Pandorx project owner
- **Work item:** `workflows-templates-a39` (A39.1/A39.2, epic #73)
- **Related:** [ADR 0033](0033-task-revision-and-authority.md), [ADR 0034](0034-context-package-manifest.md), [ADR 0039](0039-versioned-refinement-approvals.md), [ADR 0040](0040-execution-run-authorization.md), [ADR 0042](0042-human-checkpoint-answers.md); [A39 audit](../architecture/workflows-templates-a39.md), A42
- **Extends:** ADR 0040's frozen identity to the flow template that produced the run; does not change its authorization rule.

## Context

A workflow in pandorx is a `FlowSpec`: YAML loaded by path or a spec built in
Go (`internal/orchestration/domain/flow.go:40-54`,
`cmd/pandorx/setup_flow.go:183-204`,
`internal/orchestration/app/run_flow/run_delegated.go:893-920`). The spec has
no schema or version field, and the lineage records only `FlowName`
(`internal/orchestration/domain/lineage.go:39`). Resume compares name and task
(`internal/orchestration/app/run_flow/service.go:748`), and the receipt's
`PolicyHash` is a hash of the name, not of the policy
(`lineage.go:605,720-723`). A flow edited in place, or a built-in flow changed
between binaries, silently changes what an in-flight lineage runs. Prompt text
is not reconstructable from the lineage (A42; `service.go:874-896`).

Versioned identity already exists for other artifacts: capabilities
(`internal/governance/domain/capability.go:125-137`), frozen dispatch config
(`internal/orchestration/domain/frozen_config.go:28-47`), proposal revisions
(ADR 0039), task revisions (ADR 0033) and the SQLite schema
(`internal/shared/platform/sqlite/engine.go:24`). The flow template has none.

## Decision

A flow template has an explicit identity, a published version is immutable, and
every instance pins the exact identity it started with.

### D1. Identity is `(schema, name, version)` plus a canonical content hash

`FlowSpec` gains an optional `schema` (`pandorx.flow/v1`) and a `version`
string. The hash is computed over the normalized, execution-relevant spec:
name, schema, version, providers (sorted by name), steps in declaration order
with trimmed fields and sorted lenses/dependencies, vars, profiles, review
flags and budgets. `description` is excluded because it does not change
execution. Absent schema/version means a legacy unversioned template, still
loadable.

### D2. A published version is immutable; a new version is a copy

The same `(schema, name, version)` must always produce the same hash. Changing
a template means copying it and editing the copy under a new version; the old
version is never mutated and stays available for instances that pinned it.
Immutability is verified by a checked-in golden manifest of the shipped
templates and by the resume check, not by a mutable registry.

### D3. An instance pins the exact identity and never switches

The lineage stores `flow_schema`, `flow_version` and `flow_hash` when it is
created. Resuming requires the loaded spec to match all three (and the name
already checked today). A mismatch is a typed drift error naming both
identities; there is no automatic upgrade to the latest version. An in-flight
instance keeps running on its pinned template.

### D4. A legacy instance adopts one pin once

A lineage persisted before this contract has no pin. On its first resume the
loaded spec is hashed and persisted; from then on it is immutable. This is a
one-time adoption, never a re-pin, and it is documented as best effort for
instances that were already in flight.

### D5. Storage is additive and needs no DDL

The identity travels in the lineage JSON payload, so `lineages.flow_name`
(`internal/shared/platform/sqlite/schema_workspace.go:8-17`) is unchanged and
old binaries keep reading old columns. If a later query needs the version as a
column or index, that is an additive workspace migration after v21 with the
existing backup mechanism. Existing lineages remain readable.

### D6. Pinning is integrity, not authorization

A pinned template does not decide anything. The plan and review checkpoints,
the `refinement_approvals` ledger (ADR 0039) and the delegated-role guard
(ADR 0040/0032) are unchanged; a version bump never skips a mandatory
approval. The receipt's `PolicyHash` may attest the pinned identity instead of
the name hash, without changing authorization.

### D7. Scope

Only flow templates are versioned here. Prompt assembly and its manifest belong
to A42/ADR 0034; PDD document templates keep their living-document revision
(A33/A35); domain profiles, capability profiles and hook manifests keep their
current models. No second template engine or registry is introduced.

### D8. Governance

No code closes GitHub issues; epic #73 stays open until a human closes it. No
MCP surface is added.

## Consequences

- An in-flight lineage cannot silently switch to an edited flow; the failure is
  explicit and names both versions.
- Published versions become auditable: a golden manifest fails CI when content
  changes without a version bump.
- Legacy lineages gain a pin on first resume; ones never resumed stay
  unversioned and readable.
- Flow authors must copy-and-edit instead of editing in place, which is the
  intended cost.
- No schema migration is required by this contract.

## Alternatives considered

1. **A `flow_templates` table or registry.** Rejected: no consumer needs it and
   it would be a new mutable authority, against the epic's "no generic engine".
2. **Rely on Git history and editing in place.** Rejected: an in-flight
   instance has no way to notice, and a built-in flow lives in the binary.
3. **Hash-only identity.** Rejected: every edit would silently become a new
   version; a human-readable version is what makes immutability checkable.
4. **Auto-upgrade in-flight instances to the latest version.** Rejected: it
   changes the work under a running approval.
5. **Version prompt templates separately.** Rejected: A42/ADR 0034 owns prompt
   composition; the flow hash already covers the embedded text.
6. **Enforce immutability with file permissions or a store.** Rejected: flow
   files are local input and the OS account is the only boundary (ADR 0032).

## Sources

- `docs/architecture/workflows-templates-a39.md`
- `internal/orchestration/{domain/{flow.go,lineage.go},app/run_flow,adapters/{cli,tui}}`; `internal/shared/platform/sqlite`; `cmd/pandorx/setup_flow.go`
- ADR 0032, 0033, 0034, 0039, 0040, 0042
