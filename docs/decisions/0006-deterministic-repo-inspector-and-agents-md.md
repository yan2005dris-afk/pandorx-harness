# ADR 0006: Deterministic Repository Inspector and AGENTS.md Materialization

- **Status:** Accepted
- **Date:** 2026-10-18

## Context

Coding agents often consume significant token budgets and attention spans inspecting repositories from scratch using exploratory prompts or repetitive tool invocations. Moreover, when agents make incorrect assumptions about git workflows, author identities, or project structures, developers face git divergence and architectural drift.

Rather than relying on non-deterministic LLM discovery turns, `pandorx` must inspect the local repository deterministically using native algorithms before invoking any AI agent.

## Decision

1. **Deterministic Workspace Scanner:**
   - Execute a native Go scanner during `pandorx init` or desktop workspace load.
   - Inspect `.git` metadata: retrieve `user.name`, `user.email`, active branch, and remotes.
   - Inspect GitHub CLI (`gh`): if present, query repository origin, default branches, and project metadata.
   - Inspect project artifacts: scan root manifest files (`package.json`, `go.mod`, `pom.xml`, `Cargo.toml`) to automatically identify language, framework (e.g., NestJS, Go Cobra), test runner (Vitest, Go test), and architectural structure (`src/domain`, `src/application`, `src/adapters`).
2. **Deterministic Context Report:**
   - Package all findings into a structured, lightweight `RepositoryInspectionReport` generated in milliseconds without LLM cost.
   - Inject this report directly into the Orchestrator's initial context turn, only allowing the model to search deeper if explicit gaps remain.
3. **`AGENTS.md` Materialization:**
   - Automatically generate and maintain an `AGENTS.md` in the project root.
   - Include project summary, git workflow (GitFlow conventions), commit guidelines, architectural invariants, and active agent roles.

## Consequences

- Saves hundreds of thousands of tokens by eliminating exploratory agent turns.
- Enforces strict human author identities and git conventions across all agent commits.
- Serves as a deterministic bridge between the local filesystem and agent reasoning.
