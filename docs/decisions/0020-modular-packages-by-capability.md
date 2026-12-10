# ADR 0020: Modular organization by business capability

- **Status:** Accepted
- **Date:** 2026-11-02
- **Accepted:** 2026-11-02 (WU1 piloto mergeado: `internal/workspace` colapsado)
- **Supersedes:** [ADR 0013: Folder structure — bounded contexts with three slots](0013-folder-structure-bounded-contexts.md)
- **Context:** `internal/` architecture across bounded contexts

## Context

ADR 0013 introduced a rigid 3-slot layout (`domain/`, `application/<use-case>/`, `adapters/`) for each bounded context in `internal/`. While intended to guarantee clean boundaries, in practice it caused significant architectural friction:

1. **Artificial fragmentation:** Modifying or adding a simple feature requires touching 4 to 6 files across deeply nested directories.
2. **Empty or trivial packages:** Small contexts like `internal/workspace/` maintain a `domain/` package containing only a `doc.go` without types, and single-file application use-case folders.
3. **Accidental complexity:** Unidiomatic Go patterns with excessive boilerplate interfaces, stuttering package names, and unnecessary indirection that slows down comprehension and maintenance.
4. **Precedent:** The pattern proven in `CotizacionCamisa` organizes Go backends by vertical business capabilities, colocation of related logic, and package collapsing where separation does not buy independence.

## Decision

Supersede ADR 0013's mandatory three-slot layout. The codebase transitions to **Modular Organization by Business Capability (Vertical Slices)** following these core principles:

### 1. Colocation by Capability
- Files that change together for the same business reason live together.
- A capability encompasses its handlers/CLI commands and its service logic,
  without artificial layer boundaries.
- **The adapters are the exception, and they have their own reason.** An
  adapter changes with the technology it talks to and with the format it
  persists or renders, which is not always the business reason of the use
  case that consumes it. Every adapter of a context therefore lives in one
  drawer, `internal/<context>/adapters/<technology>/`. See §4.

**Amended 2026-11-02 (WU5c).** The first version of this section said that a
capability encompasses "its storage interactions" as well. That sentence put
the persistence of the use case next to the use case, which split the
adapters of a context across two rules — inside the capability when one owned
it, at the level of the context when several shared it — and the two rules
had to be remembered separately. The adapters now live in one drawer per
context, and the rule for finding one is a single path.

### 2. Collapsing Small Contexts
- If a bounded context represents a compact domain (e.g. `internal/workspace`), all its code lives directly in the root package (`internal/workspace/workspace.go`, `service.go`, `fs.go`, `cli.go`).
- Subdirectories are strictly forbidden unless a distinct, independently evolvable capability emerges.

### 3. Rules for Sub-packages (When a capability earns a folder)
A capability earns a sub-folder under a context if and only if:
1. It represents an autonomous flow recognized by users or the system (e.g. `providers` in `orchestration`).
2. It can be isolated without creating circular dependencies.
3. It imports common shared domain types from the parent context package, while the parent context never imports the sub-capability directly.

**Amended 2026-11-02 (WU2).** The first version of this rule cited `detect`
in `agents` as an example of a capability that earns its folder. It was wrong
on the third condition: `agents/adapters` imported `agents/application/detect`
for `Descriptor`, `LocationSpec`, `RootSpec` and `Service`, so the parent
imported the sub-capability directly. `detect` was collapsed into the root
`agents` package in WU2. `providers` in `orchestration` is the example that
actually satisfies all three conditions, and it is the one that stays.

A capability whose parent must import it has not been isolated: it has been
moved. The test is condition 3, not the name of the folder.

### 4. Ports and Adapters (amended 2026-11-02)

A port is an interface the use case declares. An adapter is a concrete
implementation that lives in its own folder, named after the technology it
talks to.

```text
<capability>/
  <thing>.go                    the port: type Repository interface
  service.go                    the use case that consumes the port
  <technology>/
    <thing>_<technology>.go     the adapter: type RepositoryPostgres struct
```

The canonical example, in the words of the person who asked for it:

```text
user/
  user_repository.go                    the port (interface)
  service.go                            the use case
  postgres/
    user_repository_postgres.go         the adapter (implementation)
```

Four rules follow, and they are not negotiable:

1. **The port never lives in the adapter folder.** The interface is declared
   where it is consumed, next to the use case that needs it.
2. **The adapter folder is named after the technology**, not after the layer.
   `postgres/`, `bbolt/`, `fs/`, `host/`, `catalog/`. A folder called
   `adapters/` says nothing on its own: it is a drawer, not a boundary — so
   the drawer holds sub-folders named after the technology, and the drawer
   itself answers a different question: *what does this context talk to?*
3. **The adapter is named `<Thing><Technology>`**: `RepositoryPostgres`,
   `ChatRepositoryBbolt`, `ConfigStoreFS`, `EnvironmentHost`. Reading the type
   tells you what it is and what it talks to.
4. **Every adapter of a context lives in the drawer of that context**,
   `internal/<context>/adapters/<technology>/`. There is one place to look,
   and there is no exception: an adapter shared by several capabilities
   (`project/adapters/bbolt/`, which satisfies `worklog.Repository`,
   `profile.ProfileReader` and `wizard.DecisionStore` at once) and an adapter
   that belongs to no capability of its context (`project/adapters/orchestrator/`,
   the bridge to the ports declared in `orchestration`) live there too.

   The port does not move. It stays with the use case that consumes it, and
   the adapter declares with a compile-time assertion which port it
   satisfies, so the pairing is a build-time fact and not a comment:

   ```go
   var _ inspect.WorkspaceReader = (*WorkspaceInspectorFS)(nil)
   ```

**Amended 2026-11-02 (WU5c).** The first version of this rule — added the
same day, after WU5b — put the adapter folder *inside* the capability that
owns it, with two exceptions at the level of the context. That made the tree
predictable for the reader who already knew the owner and unpredictable for
the one who did not, and it meant an adapter changed with the use case even
when it really changed with the technology: the mirror of the profile changes
with the format of `MEMORIES.md`, and the inspector changes with the
vocabulary of the signals, but both are filesystem work. The drawer gives
every context one path for its infrastructure, and the assertion keeps the
pairing with the port verifiable.

### 5. Layout Blueprint

```text
internal/<context>/
  <context>.go          pure domain types and aggregate roots shared across the context
  service.go            context-level coordination (when small)
  cli.go                Cobra subcommands for this context (when small)
  <capability>/         autonomous capability (only when justified by complexity)
    <capability>.go     service and orchestration of this capability
    <thing>.go          the port this capability consumes
  adapters/             every adapter of this context, by technology
    <technology>/
      <thing>_<technology>.go
```

**Amended 2026-11-02 (WU5c).** The first version of this blueprint showed the
technology folder inside the capability, with the adapter belonging to the
capability that declared the port it satisfied. The drawer of §4 replaced it:
the capability keeps the port and the service, and the context keeps the
adapters. The blueprint of §3 still decides which capability earns a folder;
§4 decides where the adapters live.

## Migration Strategy (Phased Rollout)

The migration is executed incrementally via PDD work units:
- **WU1 (Pilot):** `internal/workspace` — Collapse into single root package.
- **WU2:** `internal/agents` — Collapse `domain`, the manifest store and `detect/` into a single root package. `detect` does not earn its folder: the parent imports it (see §3, amended 2026-11-02).
- **WU3:** `internal/chat` — Consolidate conversational session and adapters.
- **WU4:** `internal/governance` — Restructure `config` and `capabilities`.
- **WU5:** `internal/project` — Consolidate inspect, profile, wizard and the work
  log. The context has four use cases, not three: leaving `worklog` in the old
  shape would have left the context carrying two conventions at once. The pure
  types move to the root package `project` and the four capabilities lose the
  `application/` layer. The adapters follow §4 and live in
  `project/adapters/{bbolt,fs,terminal,orchestrator}/`. See
  `pdd/refactor-modular-packages/wu5-plan.md`.
- **WU6:** `internal/orchestration` — Group by flow runner, lineage, providers, and MCP.

**Retrofit (2026-11-02).** WU1, WU2 and WU3 were done before §4 existed, and
each one left its adapters flat in the root package. They are corrected under
§4 before WU4 starts, so the repository never carries two conventions:

| Context | Port | Adapter | Moves to |
|---|---|---|---|
| `workspace` | `Initializer` | `FSInitializer` | `workspace/adapters/fs/initializer_fs.go` |
| `chat` | `ChatRepository` | `BoltChatRepository` | `chat/adapters/bbolt/chat_repository_bbolt.go` |
| `agents` | `Environment` | `HostEnvironment` | `agents/adapters/host/environment_host.go` |
| `agents` | `ManifestReader` | `ManifestStore` | `agents/adapters/fs/manifest_store_fs.go` |

**Drawer retrofit (2026-11-02, WU5c).** The drawer of §4 arrived after the
retrofit above, and it moved the adapters of the six contexts that were
already restructured one level up, into `internal/<context>/adapters/`. The
seventh, `orchestration`, already had an `adapters/` drawer with 88 files in
it: WU6 is what organizes that one by technology.

## Consequences

- Significantly reduced file jumping and cognitive load during development.
- Idiomatic Go packages where directory names scream their capability rather than abstract technical layers.
- Full backwards compatibility maintained throughout incremental migrations with `go test ./...` in green at each step.
