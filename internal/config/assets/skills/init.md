---
name: pandorx:init
description: Run adaptive, SQLite-first project onboarding and invariants discovery via pandorx init.
trigger: pandorx init
license: Apache-2.0
---

# pandorx:init

Use `pandorx:init` to initialize a repository for Pandorx and build its initial project knowledge in SQLite (`~/.pandorx/projects/<name>/pandorx.db`) without cluttering `pdd/`.

## Agent Workflow (Recommended inside an AI coding agent)

Do **not** launch the interactive TUI inside an agent session. Follow this adaptive flow instead:

1. **Bootstrap workspace & auto-detect stack**:
   ```bash
   pandorx init --bare
   ```
   This initializes `.pandorx/` and persists objective repo signals/dependencies in SQLite.
2. **Inspect the real codebase**:
   Read the repo layout, README, build/test configuration, and any existing memory (`pandorx memory search "..."`). Never ask the user questions whose answers are already obvious in the code.
3. **Adaptive conversational interview**:
   Ask the user concise, open-ended questions focused on what the code cannot tell you:
   - Business purpose, core users, and non-goals.
   - Architectural invariants, hard constraints, and forbidden patterns.
   - Edge cases, external integrations, deployment model, or team conventions.
4. **Persist knowledge in SQLite**:
   Save each confirmed decision/invariant with provenance:
   ```bash
   pandorx memory remember --category architecture --title "..." --content "..." --source-url "repo://README.md"
   ```
5. **Optional follow-ups**:
   - Offer `pandorx init --sync-docs` (or `pandorx sync-docs`) to pre-load docs for detected libraries into the global knowledge DB.
   - Only run `pandorx init --export-pdd` if the user explicitly wants Markdown mirrors in `pdd/context/` and `AGENTS.md`.

## Terminal / CI Invocation (Direct CLI)

```bash
# Interactive Bubble Tea TUI in a terminal (auto-detect fallback in non-TTY/CI)
pandorx init

# Re-run onboarding on an already-initialized workspace
pandorx init --reconfigure

# Optional: export Markdown mirrors or sync dependency docs
pandorx init --export-pdd
pandorx init --sync-docs
```

Use `pandorx capability profile effective` to inspect roles, `pandorx memory search` for project context, and `pandorx task list` for active work items.
