# ADR 0003: Deprecate Wails in favor of Interactive Terminal Interface (TUI) and CLI

- **Status:** Superseded (by TUI / CLI workflow)
- **Date:** 2026-10-24

## Context

pandorx originally explored exposing orchestration capabilities through a Wails-based graphical desktop application. However, incorporating an embedded WebKit browser, React toolchains, and desktop packaging introduced significant cognitive and build overhead (178MB of node_modules, WebKitGTK runtime dependencies on Linux), drifting the core research effort away from the primary scientific objective: multi-agent governance, contract conformance, and deterministic sandbox verification.

## Decision

Supersede the Wails desktop frontend in favor of an **Interactive Terminal User Interface (TUI)** built in Go with Bubbletea, accompanied by the existing CLI.

The TUI provides:
1. Interactive machine configuration, agent capability detection, and credential setup.
2. Lightweight, distraction-free Human-in-the-loop (HITL) approval for architectural plans.
3. Zero web/Node.js dependencies on the host, producing a single, self-contained Go binary.

## Consequences

- The `cmd/pandorx-gui/` package and its web frontend are removed.
- Inbound desktop bridge adapters (`desktop.go`) are eliminated across bounded contexts.
- Compilation is fast and native across all environments with `go build -o bin/pandorx ./cmd/pandorx`.
- Scientific focus is preserved on the orchestration engine, AST verification, and multi-provider benchmarks.
