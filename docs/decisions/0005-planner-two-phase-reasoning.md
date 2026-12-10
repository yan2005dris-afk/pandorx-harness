# ADR 0005: Two-Phase Reasoning for the Planner Agent

- **Status:** Accepted
- **Date:** 2026-10-02

## Context

The thesis evaluation committee (Feedback R01) established a strict ceiling of a maximum of three specialized agents for the curricular project:
1. **Planner** (Planificador)
2. **Implementer** (Implementador)
3. **Verifier** (Verificador)

During requirement definition, software engineering distinguishes between business/functional analysis (user stories, functional/non-functional requirements, acceptance criteria) and technical/architectural design (contract definitions, TypeScript interfaces, task breakdowns). Creating separate agents for each discipline would exceed the three-agent limit and introduce inter-agent communication overhead and token inflation.

## Decision

Consolidate both requirements refinement and architectural design into a single **Planner Agent** using a structured two-phase reasoning process:

1. **Phase 1 — Functional Specification:**
   - Elicitation and formalization of Functional (FR) and Non-Functional Requirements (NFR).
   - User stories with explicit acceptance criteria and tolerance thresholds.
2. **Phase 2 — Technical and Contractual Design:**
   - Strict interface definitions: OpenAPI 3.1 contracts and TypeScript port interfaces (`interface`).
   - Atomic task decomposition with acceptance tests mapped directly to the Implementer.

The combined output is presented to the human developer in a single Human-in-the-Loop review gate before proceeding to implementation.

## Consequences

- Strictly adheres to the three-agent ceiling mandated by academic reviewers.
- Eliminates context loss, round-trip latency, and token waste associated with inter-agent handoffs between business and technical roles.
- Provides the human developer with a unified, cohesive plan covering both business intent and architectural contracts in one approval step.
- Preserves compatibility with future extensibility (e.g., separating roles in post-thesis phases if desired).

## Amendment — 2026-10-24: product roles and thesis evaluator

The earlier three-agent topology is superseded for the Pandorx product role
catalog. Pandorx defines four product roles: **Orchestrator, Planner,
Implementer, and Reviewer**. The thesis sandbox verifier is not a Pandorx role
or runtime component: it is an external deterministic evaluator used to produce
objective evidence for the experiment (static checks, tests, and contract
conformance). It is not counted among the four product roles.


## Amendment — 2026-11-07: Planner consolidated into the Orchestrator

The four-role catalog from the 2026-10-24 amendment is superseded. Pandorx now
defines three product roles: **Orchestrator, Implementer, and Reviewer**. The
Planner role was consolidated into the Orchestrator (`aa52670`, #205): the
Orchestrator plans the work, specifies the architecture, breaks it down, and
delegates. The planning responsibility this ADR assigns to the Planner is now
the Orchestrator's. The human approval gate sits between the Orchestrator and
the Implementer and is not an agent role. The thesis sandbox verifier remains
an external deterministic evaluator and is not a product role.
