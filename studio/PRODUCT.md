# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

Developers working in a project repository who use Pandorx Studio to converse with coding agents and coordinate work on that project.

## Product Purpose

Pandorx Studio is the desktop interface for operating Pandorx's multi-provider coding-agent orchestration. Its primary workflow is a persistent conversation with the orchestrator about an opened project, while keeping task, event, and provider tools available. Success means developers can start or resume a conversation, follow the agent's response, and reach supporting project controls without losing the conversation context.

## Positioning

Pandorx coordinates coding-agent CLIs through typed roles and a bounded correction cycle, records each provider invocation in an append-only lineage, and seals a terminal review receipt. Studio exposes that governed workflow through a desktop interface rather than presenting only an untracked stream of chat messages.

## Operating Context

Studio runs as a Wails desktop application with a React and TypeScript frontend. Developers open a project workspace, select or resume a conversation, send messages to the orchestrator, and use project-scoped task context and local commands when needed. The chat experience is the primary entry point; task, event, and provider controls remain available as secondary tools.

## Capabilities and Constraints

- The existing chat supports streamed responses, saved conversations and resumption, task context, slash commands, and confirmed local `!` commands.
- Preserve those chat capabilities while changing the interface structure.
- Keep Pandorx's provider orchestration, execution evidence, and receipt governance intact; this UI work does not redefine backend behavior.
- The user cited Codex and Claude as interaction references for the desktop chat experience.
- Provider and task capabilities vary by workspace and configuration; the interface must not imply that unavailable agents or operations are active.

## Brand Commitments

- Product name: Pandorx Studio.
- The established interface system uses Tailwind CSS v4, Aurora v1 color tokens, Geist and Geist Mono, and shared Radix-based primitives.

## Evidence on Hand

- `../README.md` documents Pandorx's multi-provider orchestration, typed roles, bounded correction cycle, lineage, and terminal review receipt.
- `frontend/src/app/App.tsx` and `frontend/src/app/StudioShell.tsx` document the current desktop navigation and initial Overview route.
- `frontend/src/chat/ui/ChatPanel.tsx` documents the current chat interactions and capabilities.
- No user research, customer metrics, or external product claims have been supplied; do not invent them.

## Product Principles

- Make the conversation the fastest path into Studio.
- Keep project tools discoverable without making them compete with the chat.
- Preserve the existing chat behavior and the governance evidence that distinguishes Pandorx.
- Show only provider and execution capabilities supported by the active workspace.
