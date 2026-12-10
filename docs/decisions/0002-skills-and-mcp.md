# ADR 0002: Shared skill catalog and MCP profiles

- **Status:** Accepted
- **Date:** 2026-08-27

## Context

Claude Code, Antigravity, OpenCode, Codex, and future providers expose different
ways to load instructions, skills, tools, and MCP servers. Users still need one
consistent way to manage those capabilities from both the TUI and desktop app.
Provider-specific configuration must remain possible without making flows
provider-dependent.

## Decision

Introduce a provider-neutral capability model with three concepts:

- **Skill:** reusable instruction bundle with stable id, version, description,
  source, and optional provider rendering metadata.
- **MCP server:** named tool/resource endpoint with transport, command or URL,
  environment references, capabilities, and health state. Secrets are references
  only; credentials never enter flow files or receipts.
- **Agent profile:** a named composition of skills and MCP servers, plus provider
  and model defaults. A flow selects profiles by role/provider reference.

The catalog is shared by all clients. TUI and desktop are inbound adapters over
application services; neither writes provider configuration directly. A
provider adapter receives a rendered, validated capability bundle and translates
it to that provider's CLI/API invocation.

Initial application boundaries should be:

```text
src/application/manage_capabilities/
src/domain/capability.go
src/adapters/outbound/capabilities/
```

The first implementation should support local declarative catalog files and
process-based MCP transports. Remote synchronization, marketplace behavior,
and automatic skill installation are explicitly out of scope for the first
vertical slice.

## Safety rules

- Validate skill and MCP identifiers before persistence.
- Do not persist raw secrets; use environment/keychain references.
- Require explicit profile selection for a run; do not silently inherit the
  host's global agent configuration.
- Record the resolved capability ids and versions in lineage metadata so runs
  remain explainable and reproducible.
- Treat MCP tools as untrusted capabilities: allowlist tools per profile and
  expose health/errors to the user before execution.

## Consequences

- Provider adapters gain a stable input model while retaining native rendering.
- The same profiles can be selected from TUI and desktop.
- Capability resolution becomes part of run validation and receipt provenance.
- We need a schema/versioning policy before implementing persistence.
