# ADR 0024: Pandorx Native Review Lenses and Optimized Audit Engine

- **Status:** Proposed
- **Date:** 2026-11-08
- **Tracks:** Issue #252, PDD Reviewer role specification, ADR 0016

## Context

Pandorx previously inherited the 4 generic review lenses from Gentle AI (`review-risk`, `review-resilience`, `review-readability`, `review-reliability`) executed serially through the engine. While mathematically sound, this model had three friction points:
1. **Serial Latency & Redundant Context**: Running 5 identical round-trips against an LLM sending the same diff wastes time and tokens on simple single-file changes.
2. **Missing Architectural & Cognitive Focus**: Common software engineering defects were unaddressed by the lenses:
   - Reinventing the wheel (writing custom helpers when standard components already exist in the codebase).
   - Monster functions with runaway cognitive or cyclomatic complexity (deeply nested conditionals, 150+ line methods).
3. **Lack of Native Identity**: Pandorx has its own Plan-Driven Development (PDD) methodology and needs review dimensions that mirror its architectural values.

## Decision

We establish the **5 Pandorx Native Review Lenses** and a multi-tier execution strategy in the harness:

### 1. The 5 Native Pandorx Lenses

1. **`specs-contract` (Specs & Contratos)**:
   - Validates that every specification $S_1..S_n$ in the PDD task document has observable verification evidence.
   - Verifies input/output contracts (sections 4 & 5 of `plan.md`).
2. **`reuse-cohesion` (Reutilización y Anti-Duplicación)**:
   - **Pre-check**: Did the implementer check the repo before writing new helpers? Did they reinvent existing utilities (e.g. `textutil`, storage adapters, platform helpers)?
   - **Cohesion**: Does this change duplicate logic found elsewhere in the tree? Should it be factored out into a shared domain or platform helper?
3. **`complexity-clarity` (Complejidad Cognitiva y Ciclomática)**:
   - Enforces single responsibility and reasonable function length.
   - Flags monster methods and deep nesting (> 3-4 levels) that require decomposition into smaller, testable sub-functions.
4. **`security-resilience` (Seguridad y Resiliencia)**:
   - Enforces fail-closed validation, sandbox bounds, credential safety, and graceful degradation under failure.
5. **`adversarial-invariants` (Invariantes y Adversarial)**:
   - Tests boundary conditions, concurrency/races, and property-based verification (PBT with Rapid) when invariants are declared.

### 2. Multi-tier Execution Strategy

- **Consolidated Single-Pass (`review-lite`)**: For low-risk changes (`Risk: none`, diffs under ~100 lines), all 5 dimensions are evaluated in **one single shared-context prompt**, reducing network calls from 5 to 1.
- **Parallel Multi-Lens (`fan-out / fan-in`)**: For high-risk or complex changes, the independent lenses run **concurrently** via goroutines/`errgroup` instead of serially.

## Consequences

- Faster reviews for small changes (10-15s instead of 60-90s).
- Active protection against codebase bloat, monster functions, and duplicated code.
- Clean architectural alignment with Pandorx PDD methodology.
