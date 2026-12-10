# ADR 0015: Delegation through an MCP server, with a home-scoped capability catalog

- **Status:** Accepted
- **Date:** 2026-10-19
- **Tracks:** [#14](https://github.com/yan2005dris-afk/pandorx/issues/14)

## Context

pandorx detects the external agents and knows where each one keeps its
configuration. The other half of that sentence was never fixed: **what pandorx
puts on top of those agents, and how two agents hand work to each other.**

Three things forced the question.

**The capabilities are global; the knowledge of a project is not.** The
orchestrator agent, the transversal skills and the MCP servers are the same on
every machine. The architectural knowledge —the eight stages of a project—changes
with the project. The catalog of the project already exists, at
`<workspace>/.pandorx/pandorx.db`. There was **no home-scoped catalog at all**.

**The orchestrator could not delegate.** `run_flow` chains the steps of a flow
spec and pastes the output of one into the prompt of the next. The orchestrator
is a *step*, not an agent that can call another agent. For one agent to hand a
task to another, the work has to leave pandorx — and a step that leaves pandorx
leaves the lineage **without a sealed record**, and the receipt with a hole.

**The context travelled as text.** `renderContext.PreviousOutput` carried the
whole output of the previous step into the next prompt. The context of an
implementer grew with the size of the plan, and the plan was dissolved into a
string that could not be checked.

Two reference implementations had already answered parts of it.

**gentle-ai** installs a custom agent as a `SKILL.md` into the skills directory
of each agent, because the native subagent directory is empty for Codex and for
Antigravity: the native subagent is **not portable**, the skill is. It also
delimits the system prompt with `<!-- gentle-ai:ID -->` markers instead of
merging it, so a file that belongs to the human is never rewritten.

**pi-subagents** makes the parent session the orchestrator, the role a catalog
entry, and exposes the delegation tool only when the delegation is authorized:
*"Complexity alone does not authorize delegation."*

## Decision

### 1. The caller names a role; the role names the runtime

The delegation tool receives a **role**, never a runtime.

```text
delegate(role="implementer", task="…")
        │
        ├─ rol "implementer" → AgentProfile{Provider, Model, SkillIDs, MCPServerIDs}
        ├─ Provider  → el runtime
        ├─ Model     → el modelo
        ├─ SkillIDs  → la instrucción del rol + las capabilities
        └─ se materializa y se corre
```

The role of `pi-subagents` is the `AgentProfile` pandorx already has. The
instruction of a role is one of its skills, so a role published to the agents and
a role executed by pandorx are **the same artifact**. The orchestrator may be any
of the detected agents and never needs to know which CLI will run the work.

### 2. The global catalog is its own file

`~/.pandorx/capabilities.db`, a bbolt file with the same schema and the same
bucket names as the workspace catalog (`agent_profiles`, `skills`,
`mcp_servers`). It is opened when it is needed and closed by the caller, like
every other bbolt sink.

It has **no lineage bucket and no chat bucket**. A lineage is the record of one
run inside one workspace, and a chat message belongs to a session of one
workspace; neither is global.

Being a file of its own means the global catalog and the workspace catalog can be
open at the same time. What it does **not** mean is that the same file can be
open twice: bbolt forbids concurrent opens, so every store keeps the rule of one
open handle per file.

Putting it in the workspace file would **duplicate the global content into every
repository**, which is exactly what "global" must not mean.

### 3. The resolution starts in the project catalog

```text
1. catálogo de PROYECTO   <repo>/.pandorx/pandorx.db → agent_profiles
2. si no está, catálogo GLOBAL   ~/.pandorx/capabilities.db → agent_profiles
3. fusión con precedencia PROYECTO > GLOBAL
4. materializar
5. ejecutar y sellar el StepRecord
```

The project catalog comes first because **it already exists**. With this order
the delegation is usable before the global catalog does, and the global catalog
is the floor rather than a prerequisite. The project profile overrides the
global one; the capability lists are merged with the project first.

### 4. The delegation goes through an MCP server that pandorx exposes

Any agent with that server configured can delegate. The work passes through
pandorx: the server dispatches, seals the `StepRecord` and appends it to the
lineage.

An orchestrator that calls another agent directly leaves the lineage with a
hole. The server is the only path, and it launches the binaries of the closed
registry, never an arbitrary binary a client names.

### 5. The context travels by reference

The prompt of a delegated step carries identifiers —a parent step, a ticket, a
contract reference— and never the text of the previous step. The implementer
reads what it needs from the store through the API.

The minimum prompt carries **what to read, where, and for what**. A prompt with
a reference but no direction sends the implementer looking for nothing.

### 6. The delegation is authorized, and the server is what enforces it

MCP's `notifications/tools/list_changed` adds and removes tools at runtime. The
server exposes the delegation tool only when the delegation is authorized: by
the instructions of the project, by the profile, or by an explicit request. A
model that does not see the tool cannot ask for it. The authorization is
persisted, so the decision of one session survives into the next.

### 7. The board is the plan, not a queue

The work of the project is recorded in the append-only work log. The board is
that log read as a board.

The **phase of the project is free text**, in the words of the project. The
states of a run —planning, implementing, reviewing, approved— belong to the
lineage and say where **one run** is; the phase says where the **project** is,
across sessions.

The entry of work gains a **contract** —the input and the output of the task— and
**dependencies**, so a task that waits for two others can be expressed. The
ticket is the view; the lineage is the record, and the ticket never rewrites it.

### 8. Every delegation is sealed and bounded

Every delegation produces a sealed `StepRecord` with its provider, model,
hashes, tokens and cost. The correction budget travels with the work, and a
task that exhausts it ends in `escalated`, which is terminal. A delegation that
cannot be sealed leaves no half state.

## Consequences

- **The orchestrator becomes pluggable.** Any detected agent can be the
  orchestrator; the runtime of the work is a property of the role.
- **Provenance survives the delegation.** Every delegated step is sealed, so the
  receipt covers work that ran in another CLI.
- **The context of an implementer stops growing with the plan.** The plan stays
  in the store, versioned and checkable.
- **The server is a new surface of execution.** It binds to localhost, requires
  a token, authorizes by workspace and only launches registered binaries. It is
  `Risk: item 2 (security)` and needs an independent verifier.
- **Two stores exist.** The workspace catalog and the home-scoped one. The
  bucket hierarchy of ADR 0007 is extended, not replaced.
- **The work log grows two fields.** The contract and the dependencies. Both are
  optional, and the log stays append-only.
- **The flow spec keeps its place.** Its `provider_ref` overrides the default of
  the role, so the same three models can be compared over the same task without
  touching the catalog.

## Known gaps

- **The lineage is a chain, not a tree.** `AppendStep` requires that the parent
  of a step is the previous step, so two implementations in parallel cannot be
  represented in one lineage. Either the lineage is relaxed, or the parallelism
  is modelled with one lineage per branch.
- **The orchestrator that drives the chat is not decided.** The flow spec is
  currently the only producer of a lineage. If the chat composes the flow
  dynamically, the flow spec becomes one more way of producing the same tree.
- **The four lenses of the review are still driven by the engine.** If an
  external orchestrator triggers the review, the bounded correction stops being
  an invariant of the engine and becomes a convention of the prompt.
- **The semantics of an empty tool allowlist are not settled.** The allowlist
  is the only thing that bounds what a delegated agent may do, and nothing
  enforces it yet. An empty allowlist could mean *no tool at all* or *no
  restriction*, and the two differ in the direction that matters. The roles
  pandorx ships declare an empty one, and the semantics have to be settled
  before the allowlist is enforced: a guess would either block the tools of
  every role or open them.

## Amendments

### 2026-10-20 - who writes the global catalog

The decision that closed S1: **the global catalog is written by a person,
through the CLI, and no agent writes it.**

`pandorx capability --global` selects the machine-scoped catalog for the whole
command: register, update, delete, list and show. Its path is not configurable,
so `--global` and `--db` together are refused. A catalog that can be pointed
anywhere is not the trust of the machine.

The reason is not friction. The tool allowlist of a role is the only thing that
bounds what the delegated agent may do, so a caller that can define roles
escalates by indirection: it cannot call the forbidden tool, but it can invent
a role that can. The MCP server keeps a read-only handle on the catalog, and
the token it requires grants no write on any catalog.

The invariant is about the token. An agent that already has a shell has the
power of the user over the home directory, and the catalog is not the only file
there.

## Enmienda 3 - la delegación se revisa (2026-10-20)

**Decidido.** El trabajo delegado se revisa antes de cerrarse. El rol
`reviewer` del catálogo revisa la salida del rol que hizo el trabajo, con los
cuatro lentes, y las correcciones que la review pide las hace el rol que hizo
el trabajo, acotadas por el tope de corrección del ticket. Un catálogo sin rol
`reviewer` rechaza la delegación; el rol que hace el trabajo no puede
revisarse a sí mismo.

**Por qué.** El tope de corrección del ticket (enmienda 2) no tenía un ciclo
que lo consumiera: la delegación corría un solo step y lo sellaba. El tope
viajaba y se registraba, pero nada podía agotarlo, así que la escalación a
`escalated` —que §4.5 del proceso llama "el estado terminal que ya existe"—
no existía para el trabajo del tablero. Un tablero sin tope es un loop con
persistencia.

**Cómo.** La delegación deja de ser un step suelto y pasa a ser una corrida:
la revisión usa la misma maquinaria del flow (el paso por lente, la decisión
del estado terminal, el feedback agregado y la corrección que lo responde),
no una segunda implementación. La diferencia con el flow es que no hay
orquestador: el plan del trabajo es el ticket, así que la corrida arranca en
la implementación.

**Lo que no cambia.** El contrato de `delegate` sigue siendo "el llamador
nombra un rol, nunca un runtime". El revisor no lo nombra el llamador: lo
resuelve el catálogo, con la misma convención de roles que ya usa el flow
(`orchestrator`, `implementer`, `reviewer`). Y el llamador sigue sin poder
elegir quién revisa su trabajo — una revisión elegida por quien pidió el
trabajo no es una review.

**Consecuencia para el esquema del catálogo.** Ninguna: el rol `reviewer` ya
existe entre los roles que se siembran, y el esquema del catálogo sigue
fijo. Lo que cambia es el **efecto** de la delegación: ahora produce una
lineage terminal con review y recibo, en vez de una lineage en `implementing`
con un solo step.
