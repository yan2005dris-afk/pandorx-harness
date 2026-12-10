# ADR 0001: One application core with TUI and native desktop clients

- **Status:** Accepted
- **Date:** 2026-08-27

## Context

pandorx must support terminal-first workflows while also providing a graphical
application for users who need visual flow management, provider configuration,
execution telemetry, and lineage inspection. Duplicating orchestration logic in
the TUI and graphical application would create divergent behavior and weaken
governance guarantees.

## Decision

Keep the domain and application layers UI-agnostic. Expose the same application
facades to two inbound adapters:

1. Bubble Tea TUI for terminal workflows.
2. A native desktop application hosted by Go.

The desktop toolkit is intentionally deferred to a small spike. The selection
must preserve a Go host, offline/local execution, platform packaging, and a
clear boundary around the existing application services. No provider-specific
logic may be placed in either UI.

The first desktop vertical slice will cover: workspace initialization, flow
selection, provider/profile selection, run progress, findings, and receipt/
lineage inspection.

## Consequences

- Governance behavior is implemented once in `src/application` and
  `src/domain`.
- TUI and desktop clients can be developed independently after the application
  ports are stable.
- A desktop toolkit spike is required before committing to Wails, Fyne, or
  another toolkit.
- UI state must consume events/view models rather than reach into bbolt or
  provider adapters directly.
