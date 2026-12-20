# ADR 0027: Adopt `domain/`, `app/`, and `adapters/` Layout per Bounded Context

- **Status:** Superseded by [ADR 0051](./0051-flat-feature-internal-layout.md)
- **Date:** 2026-12-06

## Context

Under ADR 0020, placing pure types in each bounded context root (`internal/<context>/`) and creating one subfolder per use case led to two recurring frictions in Go:
1. Non-pure logic and I/O files drifted into context roots (`internal/orchestration/`, `internal/governance/`).
2. Micro-folders per verb/use case increased import-cycle friction and forced internal helpers to be exported.

## Decision

Adopt a symmetric 3-folder layout inside each bounded context (`internal/<context>/`):
- `domain/`: pure entities, value objects, domain errors, and repository ports (zero I/O).
- `app/`: cohesive use cases organized as files (`initialize.go`, `ports.go`, etc.); large contexts may group capabilities under `app/<capability>/`.
- `adapters/<technology>/`: concrete technical implementations (`sqlite/`, `fs/`, `lsp/`, `tui/`, `providers/`).

Migration is incremental: `internal/workspace` is the first pilot; existing contexts migrate opportunistically without big-bang rewrites.

## Consequences

- Every bounded context has a predictable, self-documenting structure.
- Zero I/O or application logic leaks into context roots.
- Fewer package boundaries inside a context reduce Go import-cycle friction.
