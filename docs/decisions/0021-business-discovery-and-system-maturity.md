# ADR 0021: Adaptive Architecture Wizard — Business Discovery and System Maturity

- **Status:** Accepted
- **Date:** 2026-11-03
- **Amends:** [ADR 0009](./0009-adaptive-architecture-wizard-question-tree.md), [ADR 0014](./0014-adaptive-architecture-wizard-provenance.md)

## Context

ADR 0009 designed the initial 8-phase onboarding interview under the assumption that every project is a greenfield development. ADR 0014 established that every workspace (greenfield or existing repository) resolves the 8 stages, but left Stage 2 (`scope_mvp`) asserting that the project scope can never be derived and must assume an MVP.

In reality, software architecture must be driven by the business domain and problem first, rather than raw technical artifacts. Furthermore, when analyzing existing brownfield projects or production codebases, asking for "MVP boundaries" is invalid: the system already has active users, contracts, and established invariants that must be preserved.

## Decision

1. **Refine Stage 1 (`system_nature`):**
   - Question expands to: *"What is the domain, business model and type of system you are building?"*
   - Options incorporate operational and business context (operational automation, B2B SaaS, B2C product, data intelligence, developer tooling).
   - The stage ID remains `system_nature` for backwards compatibility.

2. **Refine Stage 2 (`scope_mvp`):**
   - Retitled to **System maturity and intervention horizon**.
   - Question: *"What is the lifecycle maturity of this system and the scope of this intervention?"*
   - Options cover the complete lifecycle spectrum:
     - `[A]` Greenfield / new product
     - `[B]` Production system / ongoing evolution
     - `[C]` Technical refactor / modernization
     - `[D]` Maintenance / hardening
     - `[E]` Exploration / technical spike
     - `[F]` Other
   - Contextual follow-ups:
     - Greenfield (`[A]`): Out-of-scope boundaries.
     - Production/Refactor/Maintenance (`[B]`, `[C]`, `[D]`): Protected contracts and invariants.

3. **Deterministic Maturity Inspection:**
   - The repository inspector may derive positive evidence of an existing system (e.g. migration directories, multiple commit logs, production release manifests) to suggest `[B]` (Production system / ongoing evolution) with auditable evidence, while open greenfield repos remain open for interview.

## Consequences

- The agent understands business value and operating constraints before making architectural proposals.
- Brownfield projects are treated as established production systems rather than assumed MVPs.
