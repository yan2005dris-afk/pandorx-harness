# ADR 0008: Desktop Workspace Interface: Chat, File Tree and Change Visualizer

- **Status:** Accepted
- **Date:** 2026-10-18

## Context

While ADR 0003 established Wails as the desktop framework for pandorx, the initial interface was structured primarily around simple batch job execution. Modern engineering with coding agents requires an interactive workspace where the developer can converse with the orchestrator, inspect the project's folder hierarchy, and review proposed changes (diffs) before sealing the terminal receipt.

## Decision

Structure the `pandorx` Desktop UI as a three-pane development studio:

1. **Left Pane: Project Tree & Memory Overview**
   - Interactive file/directory tree view of the current workspace.
   - Indicators for modified and untracked files.
   - Quick access to `AGENTS.md` and active project memories.
2. **Center Pane: Orchestration Chat & Direct Execution Console**
   - Interactive chat interface with the Orchestrator.
   - Real-time streaming/rendering of the Orchestrator's plan.
   - **Human-in-the-Loop Gateway:** Explicit "Approve Plan", "Refine Plan", or "Execute Directly" action buttons before delegating to Implementer.
   - Real-time log of the Implementer's synthesis and 4-lens Verifier review.
3. **Right Pane: Change Visualizer (Diff & Receipt Inspector)**
   - Side-by-side or unified diff viewer showing concrete file changes before applying.
   - Terminal receipt inspector with cryptographic hash and governance metrics (CCR, test pass status, token and cost accounting).

## Consequences

- Bridges the gap between headless terminal orchestration and IDE-like ergonomics.
- Ensures developer transparency over what code the Implementer intends to touch.
- Provides a centralized hub for both direct small-task resolution and full multi-agent governance flows.
