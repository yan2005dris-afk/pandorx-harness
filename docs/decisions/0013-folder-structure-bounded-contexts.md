# ADR 0013: Folder structure — bounded contexts with three slots

- **Status:** Superseded by [ADR 0020: Modular organization by business capability](0020-modular-packages-by-capability.md)
- **Date:** 2026-10-19
- **Superseded:** 2026-11-02 — la imposición de las tres ranuras fijas queda derogada. El resto del ADR (nombres de adaptadores, colisión de paquetes `desktop`) sigue siendo referencia histórica.
- **Tracks:** [#14](https://github.com/yan2005dris-afk/pandorx/issues/14), [#15](https://github.com/yan2005dris-afk/pandorx/issues/15), [#16](https://github.com/yan2005dris-afk/pandorx/issues/16)

## Context

pandorx grew from four bounded contexts to six, and a seventh is coming. The
tree had accumulated real friction, not just volume:

- Twelve empty directories left behind by the `src/` to `internal/` migration
  and the bounded-contexts refactor, including `governance/domain/domain/` and
  five `adapters/inbound` or `adapters/outbound` directories.
- Adapter directories named inconsistently: `file` in one context and `fs` in
  another for the same technology, and `detect` named after a capability while
  its siblings were named after technologies.
- Four adapter directories named `desktop` that declared four different
  package names (`orchdesktop`, `govdesktop`, `chatdesktop`, `wsdesktop`),
  because identical package names collided when the desktop app imported
  them together. The directory name and the package name disagreed in four
  places.
- Small contexts (`shared` with five files, `workspace` with eight) carrying
  the same three-layer shape as large ones.

The rule itself was never the problem: domain holds pure types, application
holds use cases, adapters hold I/O. The problem was that the rule was applied
with six different spellings and left debris behind.

## Decision

Keep the bounded contexts and the three slots per context, and make the
naming unambiguous.

### The three slots

```text
internal/<contexto>/
  domain/        pure types, no imports outside the context
  application/   use cases, one directory per use case
  adapters/      one package: the implementations of the ports
```

A context that does not need a slot does not get the directory. There is no
empty placeholder directory anywhere in the tree.

### Adapters are one package with one file per technology

The adapter layer is a single package per context, not one directory per
technology. Every implementation lives in a file named after the technology
it implements.

```text
internal/orchestration/adapters/
  doc.go          the package doc, listing what each file implements
  bbolt.go        the lineage and capability sink over .pandorx/pandorx.db
  cli_lineage.go  the `pandorx lineage` sub-commands
  cli_run.go      the `pandorx run` sub-commands
  desktop.go      the Wails bridge: RunFlow, GetLineage
  providers/      the model provider clients, one subpackage each
```

The package is named `adapters` in every context. Where two contexts are
imported into the same file, the import site carries the alias, which is the
same rule already applied to the desktop bridges:

```go
import orchadapters "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters"
```

A technology that grows into a family of implementations earns its own
subpackage. `internal/orchestration/adapters/providers/` is the reference
case: it holds four independent provider implementations, each with its own
constructor and its own tests. A technology with several files but one
implementation keeps them side by side as `<technology>_<aspect>.go`.

### The new context: `internal/harness`

The harness is the in-process coding agent. It is a sibling of the existing
contexts, not a layer, and it follows a slightly different shape because it
is the fastest-moving part of the product:

```text
internal/harness/
  domain.go                 pure types: messages, tools, turns, budget
  ports.go                  LLMProvider, ToolExecutor, Sandbox, Recorder
  service.go                the governed agent loop
  planner.go                explainable planning and the interface contract
  adapters/
    doc.go
    llm.go                  adapters that speak a model API
    tools.go                adapters that touch the machine
    sandbox.go              adapters that run code in isolation
    tui.go                  the terminal client
```

Ports live in `ports.go`, beside the use case that consumes them, not in
`domain.go`. This matches the convention already used by
`internal/orchestration/application/run_flow/run_flow.port.go` and
`internal/governance/application/manage_config`.

### Three phases, one core

The product is delivered in three phases, and all three consume the same
core. No phase re-implements a rule that another phase already has.

1. **Configuration.** The CLI configures pandorx and the external agents it
   drives. Contexts: `config`, `agents`, `governance`.
2. **The agent.** A terminal client that behaves like a coding agent: it
   calls a model API with a controlled system prompt, uses tools, and is
   governed by pandorx. Contexts: `harness`, `chat`.
3. **The desktop.** A graphical client over the same services. It adds
   presentation, never logic. Contexts: none new.

The desktop importing a rule the CLI does not have is the signal that the
rule lives in the wrong place.

## Consequences

- The tree has seven top-level contexts, three slots each, and one adapter
  package per context. The question "where does this file go" has one answer
  per axis instead of one per combination.
- Reading a context is now a directory listing: `domain/` holds the pure
  types, `application/` the use cases, and `adapters/` a flat list of files
  named after the technology they implement.
- `internal/agents` (the registry of external agents) and `internal/harness`
  (the agent pandorx runs itself) are different things with different names.
  The first serves the configuration phase; the second serves the agent
  phase.
- The `harness` context deliberately uses role-named files instead of three
  layer directories, because it is the context most likely to change shape
  while the thesis experiments run.
- Historical ADRs and thesis documents keep the `src/` paths they were
  written with. They record what was true at the time and are not rewritten.
- The known `go vet` warning about copying a `Lineage` value that contains a
  `sync.Mutex` is unrelated to this decision and still open.
