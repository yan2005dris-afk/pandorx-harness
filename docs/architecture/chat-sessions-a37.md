# Chat conversations and sessions (A37.1)

Observed base: `develop` at `98f4c986204b232ba739e119bf3d115dc8abdb33`
(merge PR #166).

> Historical A37.1 audit. The state after the merged A37.2 (#170) and after
> A33-A36 is re-audited in [Re-auditoría A37](#re-auditoría-a37-base-post-a33-a36-y-a372);
> where the two differ, the re-audit supersedes this section.

Related epic: [#71 — A37 Conversaciones y sesiones de chat](https://github.com/yan2005dris-afk/pandorx-harness/issues/71).

Prior decisions: [ADR 0013](decisions/0013-orchestrator-persistent-session.md) (orchestrator
persistent session), [ADR 0011](decisions/0011-chat-session-concurrent-agents.md)
(chat-session concurrent agents, *Proposed*), [ADR 0016](decisions/0016-pdd-plan-driven-development.md)
(PDD plan-driven development), and `docs/pdd/roles/orchestrator.md`.

This audit describes code visible at the stated base. A listed test is evidence of
an assertion in the repository; tests were executed only where the evidence table in
the PDD plan says so. The Plan Maestro is planning input, not evidence that a unit is
implemented.

## Findings

### Surface and composition

- The only chat surface in the tree is the `pandorx setup` TUI
  (`cmd/pandorx/setup_cmd.go:105-223`; `internal/orchestration/adapters/tui/menu.go:172-176`).
  `pandorx run` is a single flow invocation with no chat or session model
  (`internal/orchestration/adapters/cli/cli_run.go:44-180`). The Wails desktop chat
  described by ADRs 0008/0010 and `docs/app/surface.md:94-126` is not in the current
  tree: `internal/chat/adapters/desktop.go` does not exist.
- The chat context is composed at the CLI root: orchestrator provider
  (`cmd/pandorx/setup_chat.go:28-86`), conversations adapter
  (`setup_chat.go:137-237`, wired at `setup_cmd.go:218-220`), formal-flow runner
  (`setup_cmd.go:205-208`, `setup_flow.go:29-119`) and artifact writer
  (`setup_cmd.go:203-204`).
- `internal/chat` has two application services, `send_message` and `manage_session`,
  plus `compact_context`, but production wires only the SQLite repository.
  `send_message.NewService` and `manage_session.NewService` are constructed only in
  tests; the TUI talks directly to the repository through its own `Conversations`
  port (`internal/orchestration/adapters/tui/model.go:333-354`,
  `cmd/pandorx/setup_chat.go:178-219`). `EventEmittingSink` has no production
  composition either (`internal/chat/adapters/bus/event_emitting_sink.go:22-69`).
- `main.go` still describes chat as "lands in v0.2" (`cmd/pandorx/main.go:15`).

### Domain and identity

- `ChatMessage` carries `ID`, `SessionID`, `Role`, `Content`, optional `LineageID`
  and optional provider provenance (`Provider`, `Model`, `TokensIn`, `TokensOut`,
  `CostUSD`, `DurationMs`) (`internal/chat/domain/chat.go:35-56`). `ChatSession`
  carries `ID`, `WorkspaceDir`, optional `ProviderSessionID`, `UpdatedAt` and
  `MessageCount` (`chat.go:79-91`).
- IDs are random: `cm_` + 64 bits for messages and `cs_` + 64 bits for sessions
  (`chat.go:104-120`).
- The TUI does not use `NewChatSessionID`: its session id is `cs_` + the first 8
  bytes of `sha256(workspace)` (`cmd/pandorx/setup_chat.go:232-237`). One workspace
  maps to exactly one conversation. `manage_session.CreateSession` would instead
  create a new random session per call
  (`internal/chat/app/manage_session/service.go:22-41`); the two identity rules are
  not reconciled.
- No task, run, role or provider identity is part of the session key.
  `ChatMessage.LineageID` exists, but only `send_message.Send` sets it
  (`internal/chat/app/send_message/service.go:346`), and that service is not wired.
  The TUI message type has no lineage field at all
  (`internal/orchestration/adapters/tui/chat.go:9-13`).

### Persistence

- Chat tables live in the per-project workspace SQLite DB
  (`internal/shared/platform/sqlite/schema_workspace.go:267-281`, `ScopeWorkspace`):
  `chat_sessions(id PK, payload, updated_at)` and
  `chat_messages(session_id, id, created_at, payload, PK(session_id, id))`, with one
  index on `(session_id, created_at)`. There is no foreign key to `chat_sessions`, no
  index on `chat_sessions.updated_at` (which `ListSessions` orders by) and no
  sequence column.
- The row is a JSON envelope plus a few duplicated columns. Every read decodes the
  payload (`internal/chat/adapters/sqlite/chat_repository_sqlite.go:89,125,161,205,237,258,311`);
  `Schema` (`pandorx.chat/v1`, `chat.go:14`) is written but never checked. There is no
  versioned payload migration beyond `CREATE TABLE IF NOT EXISTS` in the baseline DDL
  (`schema_workspace.go:267-281`, `engine.go:22-24,242-253`).
- `SaveMessage` runs one transaction that upserts the message and then updates the
  session (`chat_repository_sqlite.go:36-104`). When the session row is missing it
  creates one with `WorkspaceDir: ""` (`:67-83`), a value `ChatSession.Validate`
  rejects (`chat.go:94-102`): the repository bypasses the domain invariant.
  `MessageCount` increments on every save, including an update of an existing
  message id (`:55-65,95`), and no production code reads it.
- Ordering is not defined by the store: `ListMessages` selects every row of the
  session without `ORDER BY` or `LIMIT` (`:112`), sorts in memory by `CreatedAt` with
  an unstable sort (`:134`), then keeps the last `limit` messages (`:135-137`). A
  limit still reads the whole conversation, and messages with equal timestamps have
  no defined order.
- `SetProviderSessionID` writes the unchanged `sess.UpdatedAt` to the `updated_at`
  column (`:310-320`), while `EnsureSession` touches the same column on every open
  (`:208`): the column means "last opened" as much as "last written".
- The schema already carries `tasks.chat_session_id` and `tasks.lineage_id`
  (`schema_workspace.go:321-334`), and the board store reads and writes both
  (`internal/pdd/adapters/sqlite/board_store_sqlite.go:27-67`). No production writer
  sets either: `pandorx task create` exposes only slug, title and status
  (`cmd/pandorx/task_cmd.go:33-68`), and `ImportPDDMarkdown` leaves both empty
  (`internal/pdd/app/board/board.go:134-143`). They are plumbed but dead.
- Chat content is stored verbatim, including the full prompt and provider output.
  There is no retention, redaction or deletion policy beyond explicit
  `ClearSession`/`DeleteSession`, which no production command calls.

### Provider, model and session

- The orchestrator resolves the model of the `orchestrator` role on every turn
  (`cmd/pandorx/setup_chat.go:36-58`) and calls the provider with `SessionID` and
  `History` (`:73-85`). Whether the provider can read the workspace is decided at
  composition, not by the chat (`:60-77`).
- The provider port carries `SessionID`/`History` on the request and
  `SessionID`/`SessionResumed` on the response
  (`internal/orchestration/app/run_flow/port.go:169-204,206-244`). Adapters differ:
  claude opens or resumes a CLI session
  (`internal/orchestration/adapters/providers/claude/claude.go:112-115,219,253`),
  antigravity passes `--conversation`
  (`.../antigravity/antigravity.go:69-70`), codex resumes
  (`.../codex/codex.go:84-85`), gemini replays `History`
  (`.../gemini/gemini.go:222`), junie parses its own stream
  (`.../junie/junie.go:134,180-185`).
- The persisted provider handle is one string per chat session
  (`ChatSession.ProviderSessionID`, `chat.go:85-88`), with no provider or model that
  owns it. The orchestrator model can change between turns; a handle from provider A
  would be sent to provider B until a failed turn clears it
  (`internal/orchestration/adapters/tui/chat_conversation.go:156-169`).
- `History` replay is bounded to the last 20 in-memory messages by default
  (`chat_conversation.go:37-42,65-84`); the bound is a TUI field
  (`model.go:503-505`), not a governance setting. ADR 0013 leaves open whether to
  summarize instead of truncate and who decides the cap
  (`docs/decisions/0013-orchestrator-persistent-session.md:133-139`).
- Context compaction exists only in the unwired `send_message` service
  (`internal/chat/app/send_message/service.go:154-197`; strategies in
  `internal/chat/app/compact_context/strategy.go`). The TUI has no `/compact`
  command; `/clear` only clears the in-memory view
  (`internal/orchestration/adapters/tui/chat_commands.go:52-62`) and leaves the
  persisted session intact.

### Relation to tasks and runs

- `run_flow` lineages are persisted in the same workspace DB
  (`schema_workspace.go:8-17`), with `task` as free text. The TUI formal path
  (`REQ-...` or `/planner`) runs `run_flow` through `setupFlowRunner` and writes
  artifacts under the `pdd/` tree (`setup_flow.go:29-119`;
  `internal/orchestration/adapters/artifacts/store.go:90-149`;
  `internal/orchestration/app/report/service.go:98-214`).
- Formal-flow turns are not written to `chat_messages`. `startRequirement` and the
  `flowCompletedMsg` handler only append to the in-memory `m.Chat.Messages`
  (`internal/orchestration/adapters/tui/chat_update.go:155-206,267-309`); the
  persisted conversation receives only conversational orchestrator turns
  (`chat_conversation.go:146,191`).
- Conversely, conversational turns create no lineage or step:
  `runConversationalChatCmd` calls `Orchestrator.Complete` directly
  (`chat_conversation.go:151-155`). ADR 0013 explicitly left sealing the
  conversational turn as a `StepRecord` out of scope.
- Reopening a chat rehydrates only the conversational messages
  (`chat_conversation.go:219-243`) and recovers a pending plan from the lineage
  store, not from the conversation (`setup_flow.go:121-150`). The checkpoint is bound
  to a lineage revision, while the conversation that produced it is not persisted.
- The board task, the `pdd/` artifact tree and the lineage are three separate
  representations of a work item. No code joins them: the `tasks` identity columns
  are empty, messages have no task id, and the assistant message of a formal run
  never lands in the conversation store.

## Component and ownership map

| Component | Lives in | Created / owned by | Persistence |
|---|---|---|---|
| Chat screen state | `internal/orchestration/adapters/tui/chat*.go` | `pandorx setup` Bubble Tea model | In memory while the TUI runs |
| Orchestrator provider | `cmd/pandorx/setup_chat.go:28-86` | CLI composition | None (role config in governance store) |
| Conversations adapter | `cmd/pandorx/setup_chat.go:137-237` | CLI composition | Workspace SQLite, opened per call |
| `send_message` service | `internal/chat/app/send_message` | Tests only today | Through `ChatRepository` |
| `manage_session` service | `internal/chat/app/manage_session` | Tests only today | Through `SessionRepository` |
| Compaction | `internal/chat/app/compact_context` | `send_message` only | Summary message through the repository |
| Chat repository | `internal/chat/adapters/sqlite` | CLI composition / tests | `chat_sessions`, `chat_messages` |
| Formal flow | `cmd/pandorx/setup_flow.go` | CLI composition | Lineages and `pdd/` artifacts |
| Board task | `internal/pdd` + `cmd/pandorx/task_cmd.go` | `pandorx task` CLI | `tasks`, `subtasks` |

## Conversation data sketch

```mermaid
flowchart LR
  subgraph Workspace SQLite
    CS[chat_sessions: id, payload, updated_at]
    CM[chat_messages: session_id, id, created_at, payload]
    LIN[lineages: id, task, payload]
    TASKS[tasks: slug, chat_session_id, lineage_id]
  end
  CS -->|payload.provider_session_id| PROV[Provider session handle]
  CM -.->|payload.lineage_id, only from unwired service| LIN
  TASKS -.->|columns never written| CS
  TASKS -.->|columns never written| LIN
  TUI[pandorx setup TUI] -->|conversational turns| CM
  TUI -->|formal REQ flow| LIN
  TUI -->|plan artifacts| PDD[pdd/ tree on disk]
```

## Existing tests to consult

`go test ./internal/chat/... -count=1` passes at this base (6 packages with tests;
`internal/chat/adapters` has none). These are the relevant assertions:

- `internal/chat/adapters/sqlite/chat_repository_sqlite_test.go`:
  `TestChatRepositorySQLite_SessionsAndMessages` covers save/list/session/provider
  handle/clear/delete, but not ordering ties, limit semantics, `MessageCount`
  accuracy or missing-session creation.
- `internal/chat/app/manage_session/service_test.go`: `TestManageSessionLifecycle`,
  `TestManageSessionValidations`.
- `internal/chat/app/send_message/service_test.go`: persistence-only send, runner
  invocation with `LineageID`, recall injection and failures, provenance, manual and
  automatic compaction.
- `internal/chat/app/compact_context/*_test.go`: thresholds, anchors, strategies.
- `internal/chat/adapters/bus/event_emitting_sink_test.go`: step/completed events
  (adapter not composed in production).
- `internal/orchestration/adapters/tui/chat_test.go`: conversational session reuse,
  history bound, session drop, conversation reload, provenance persistence, pending
  plan recovery, plan decisions.
- `cmd/pandorx/setup_chat_test.go`: only
  `TestCapabilitySentenceTellsWhatTheProviderCanDo`; the SQLite adapter and session
  identity have no test here.

## Follow-up decision

A37.2 is confirmed as necessary, and the evidence says its scope is smaller than a new
conversation subsystem but larger than "wire a port":

- The identity columns already exist (`tasks.chat_session_id`, `tasks.lineage_id`,
  `ChatMessage.LineageID`), so the first step is to define which identity a message
  carries (task, run/lineage, or both) and write it from the TUI path.
- Message identity and order must be defined at the store, not only in memory: a
  per-session sequence or a stable `(created_at, id)` order, plus limit semantics.
- Migration and compatibility are real: existing sessions are keyed by workspace
  hash and payloads are unversioned JSON. A per-task session must not orphan the
  existing thread.
- Before wiring, decide whether the TUI keeps its own conversational path or uses
  `send_message`: today there are two implementations of the same turn.
- A38, A45 and A35 are named by the planning context as downstream of A37, but
  their specs are not in this repository. This audit neither confirms nor discards
  them; it records the dependency: any unit that consumes a conversation per task
  needs the identity, ordering and migration decisions above first.

## Risks

- Loss of the formal-flow conversation: closing the chat loses every message about a
  `REQ` run while the lineage survives; a human sees a pending plan with no
  conversation around it.
- Provider session misattachment when the orchestrator model changes provider; the
  failure is only discovered by a failed turn.
- Unbounded history growth: all session messages are loaded and sorted on every
  list, and the conversation is stored forever.
- Sensitive content at rest: full prompts and outputs, provider handles, no
  retention or redaction.
- Divergent implementations: TUI conversational path vs `send_message`; a fix in
  one does not reach the other.
- Workspace-path identity: moving or cloning the workspace creates a different
  session id and splits the thread.
- Silent persistence failures: the TUI delivers the answer even when the store
  write failed; only the status line reports it.

## Limits

- No runtime chat session was opened and no provider was called; behaviour is read
  from source and from the package tests executed at this base.
- The Wails desktop surface is documented but absent from the tree; this audit
  cannot characterize it.
- The Plan Maestro was not available in the worktree, so the contents of downstream
  units (A38, A45, A35) are not asserted.

## Re-auditoría A37 (base post A33-A36 y A37.2)

Base: `origin/develop` `3a6ab1d` (2026-12-18), worktree
`feat/a37-chat-sessions-audit`. Work item: `chat-sessions-a37`.

Esta sección supersede la anterior donde difiera. La auditoría A37.1 de arriba se
hizo en `98f4c98`; después se mergeó A37.2 en [#170](https://github.com/yan2005dris-afk/pandorx-harness/pull/170)
(`c95140b`, "stable message identity and ordering") y las épicas A33, A34, A35 y
A36. El objetivo es no duplicar lo entregado y acotar lo que queda de A37.2.

### Lo que A37.2 ya entregó (#170)

- Payload v2 con identidad opcional (`ChatMessage.TaskID`/`LineageID`,
  `ChatSchemaV2`); v1 y los payloads sin schema se siguen leyendo
  (`internal/chat/domain/chat.go:16-33,58-79`).
- Orden total resuelto por SQL, `ORDER BY created_at, id` con `LIMIT`
  (`internal/chat/adapters/sqlite/chat_repository_sqlite.go:147-193`; prueba
  `..._test.go:193`).
- `SaveMessage` exige una sesión existente y no la crea (`:89-100`; prueba
  `_test.go:288`); `MessageCount` solo incrementa en inserción nueva (`:102-125`;
  prueba `:244`); el schema se valida al leer (`:34-58`; prueba `:315`).
- Compatibilidad de lectura de payloads legacy probada (`_test.go:129`) e
  identidad persistida (`_test.go:348`).

### Mapa vigente

| Componente | Dónde vive | Identidad | Persistencia |
|---|---|---|---|
| Superficie de chat | TUI de `pandorx setup` (`cmd/pandorx/setup_cmd.go:205-220`); `pandorx run` no tiene chat | Pantalla de la TUI | En memoria mientras corre |
| Sesión | `ChatSession` (`internal/chat/domain/chat.go:107-131`) | `cs_` + `sha256(workspace)[:8]` (`setup_chat.go:238-249`); `manage_session` generaría ids aleatorios (`internal/chat/app/manage_session/service.go:22-41`) pero no se compone | `chat_sessions(id, payload, updated_at)` |
| Mensaje | `ChatMessage` v2 (`chat.go:58-103`) | `cm_` + 64 bits aleatorios (`chat.go:134-140`), PK `(session_id, id)` | `chat_messages(session_id, id, created_at, payload)` |
| Persistencia | `ChatRepositorySQLite` (`chat_repository_sqlite.go:19-374`) | Columnas duplicadas del payload | Workspace SQLite v19 (`internal/shared/platform/sqlite/engine.go:24`; `schema_workspace.go:283-297`) |
| Orden | `ListMessages` (`chat_repository_sqlite.go:147-193`) | `(created_at, id)`; `id` aleatorio; `created_at` lo fija el llamador o `time.Now` (`:70-76`) | Sin columna de secuencia; re-guardar un id mueve su `created_at` (`:117-122`) |
| Identidad de trabajo | `ChatMessage.TaskID`/`LineageID` (`chat.go:64-68`) | Opcional, nunca inventada por el store | En el payload |
| Proveedor | `ChatSession.ProviderSessionID` (`chat.go:111-114`) | Un string opaco por sesión, sin provider ni modelo | En el payload de la sesión |
| Tarea | `tasks.chat_session_id`, `tasks.lineage_id` (`schema_workspace.go:337-351`) | Escritas solo por la proyección de A35 (`internal/pdd/app/refinement/projection.go:139-140`) | Tabla `tasks` |
| Run | `execution_runs` (`schema_workspace.go:401-430`) | Referencias a Job/Attempt/Lineage/Step (`internal/project/domain/execution_run.go:82-101`) | Tabla `execution_runs`; sin identidad de chat |

### A35 y A36: qué existe y qué no

- **A35** añadió `Lineage.ChatSessionID`
  (`internal/orchestration/domain/lineage.go:46-49`), lo llena desde
  `RunFlowRequest.ChatSessionID`
  (`internal/orchestration/app/run_flow/service.go:791`,
  `initial_design.go:36`, `types.go:24-27`) y la TUI pasa el id derivado del
  workspace (`cmd/pandorx/setup_flow.go:93`). La aprobación proyecta
  `tasks.chat_session_id` y `tasks.lineage_id`
  (`internal/orchestration/app/run_flow/approval.go:79`;
  `projection.go:139-140`; `internal/pdd/adapters/sqlite/board_store_sqlite.go:101-117`).
  El plan pendiente se filtra por conversación o tarea
  (`setup_flow.go:153`; `internal/orchestration/adapters/tui/chat.go:112-125`,
  ADR 0039 D6).
- **A36** dio al `ExecutionRun` identidad propia con referencias opcionales al
  Lineage (`execution_run.go:82-101`; `execution_runs.lineage_id` en
  `schema_workspace.go:415`), y el lineage guarda `execution_run_id`
  (`lineage.go:122`). La tabla del run no tiene identidad de chat. El flujo
  formal de la TUI llama a `run_flow` sin crear un `ExecutionRun`
  (`setup_flow.go:85-96`), así que la mayoría de los lineages del chat no tienen
  run.
- **Consecuencia:** la cadena tarea -> sesión de chat existe solo para tareas
  aprobadas; run -> lineage -> chat existe solo si ambos punteros están llenos;
  mensaje -> tarea no existe.

### Brechas frente a conversación por tarea/run

- **G1. Sesión única por workspace.** `ChatSession` no tiene `TaskID` ni
  `LineageID` (`chat.go:107-117`) y el id se deriva solo del workspace
  (`setup_chat.go:238-249`). `tasks.chat_session_id` apunta al hilo global
  (`projection.go:139-140`), no a una conversación de la tarea.
- **G2. Identidad de mensaje sin escritor.** El puerto la transporta
  (`setup_chat.go:188-194`), pero los dos únicos llamadores pasan mensajes sin
  identidad (`internal/orchestration/adapters/tui/chat_conversation.go:146,191`).
  `send_message.Send` sí la escribiría (`send_message/service.go:231,345,355`),
  pero no se compone.
- **G3. Los turnos del flujo formal no se persisten.** Plan, decisión y resultado
  viven en memoria con `LineageID`
  (`chat_update.go:175-179,232-236,295`); al reabrir solo se rehidratan los
  conversacionales (`chat_conversation.go:219-243`).
- **G4. Orden total pero no monótono por inserción.** El desempate es un id
  aleatorio, el llamador fija `created_at`, y re-guardar un mensaje lo mueve
  (`chat_repository_sqlite.go:70-76,102-125,147-193`).
- **G5. Migración y compatibilidad de la identidad nueva sin verificar.** No hay
  migración de payloads de chat (solo `CREATE TABLE IF NOT EXISTS`,
  `schema_workspace.go:283-297`) ni una prueba que abra una base previa con
  sesiones y confirme ids estables; la lectura v1/v2 sí está probada.
- **G6. Dos implementaciones del turno.** La TUI habla con el repositorio
  (`model.go:339-355`); `send_message`/`manage_session` solo existen en tests.
- **G7. Handle de proveedor sin dueño.** Un string por sesión, sin provider ni
  modelo (`chat.go:111-114`), que se borra tras un turno fallido
  (`chat_conversation.go:156-169`).
- **G8. El flujo de la TUI no crea ExecutionRun** (`setup_flow.go:85-96`): los
  mensajes pueden nombrar lineage, pero no run.

### Unidades candidatas

**Necesarias (extienden A37.2):**

1. Identidad de conversación por `(workspace, tarea)` con el hilo legacy intacto (WU1).
2. Identidad de mensaje desde la TUI y persistencia de turnos formales (WU2).
3. Orden monótono por sesión, asignado por el store, con migración aditiva (WU3).
4. Verificación de migración y compatibilidad sobre una base previa (WU4).

**Diferidas, con dueño:**

- Propiedad y lifecycle de la sesión del proveedor: A45.1.
- DTO de lectura Task/Run/conversación para Studio: A46.1; mutaciones de
  checkpoint: A46.2/A38.
- Unificar el turno de la TUI con `send_message`/`manage_session`: cambia el
  control, no lo exige A37.2; unidad propia.
- Retención, redacción o borrado del contenido: unidad de privacidad aparte.
- Concurrencia por sesión (ADR 0011): propuesta, sin unidad comprometida.

**Descartadas:**

- Un segundo store de conversaciones: la SQLite del workspace ya es el store.
- Reescribir ids de sesiones existentes o mover mensajes al hilo de tarea: la
  migración debe ser aditiva.
- Sesión por run: fragmenta el hilo por intento; el run se resuelve por lineage.
- Añadir provider/modelo a la clave de sesión: pertenece a A45.1.
- La superficie Wails desktop: no está en el árbol.

Los riesgos y la estimación están en `pdd/progress/chat-sessions-a37.md`. No se
abrió una sesión real ni se llamó a un proveedor: el comportamiento se lee del
código y de tests. A38, A45 y A46 se citan por su issue, no por una spec completa.
