# ADR 0013: El orquestador conversacional corre en una sesión abierta

- **Status:** Accepted
- **Date:** 2026-10-25
- **Supersedes:** none
- **Builds on:** ADR 0011 (chat session + concurrent agents, *Proposed*), ADR 0014 (adaptive architecture wizard), `docs/pdd/roles/orchestrator.md`, `docs/pdd/tasks/orchestrator-session.md`
- **Tracked by:** `pdd/tasks/orchestrator-session.md`, `pdd/orchestrator-session/plan.md`

## Context

El orquestador conversacional del chat no tenía contexto, no podía leer el
proyecto y respondía con seguridad cosas que no sabía. Tres medidas, no
opiniones:

1. `internal/orchestration/adapters/providers/minimax/minimax.go` armaba la
   petición HTTP con **un solo mensaje de usuario**. Cada turno era una
   conversación nueva desde cero.
2. `internal/orchestration/application/run_flow/run_flow.port.go` — el puerto
   `Provider.Complete` es de un solo turno y `ProviderRequest` no tenía campo
   de sesión ni de historial: no había dónde transportarlo.
3. `internal/orchestration/adapters/tui/chat.go` usaba
   `minimax.NewProvider(key)` con el modelo `"MiniMax-Text-01"`
   **hardcodeados**, ignorando la asignación de roles que el flujo formal sí
   respeta. Y una API HTTP sin filesystem no puede leer `docs/`.

El síntoma: el humano pidió "revisa mi documentación" y el orquestador
especuló en vez de leer.

A la vez, `docs/pdd/roles/orchestrator.md` §2 rechaza los slash commands de
fase:

> "No hay `/plan`, ni `/apply`, ni `/review` como comandos que el humano
> tipea. Esos nombres son las **fases del método**, no una CLI... el orquestador
> decide eso, no un parser."

Y el código tenía `/ejecutar`, `/plan <tarea>` y `/plan approve|changes|reject`.
El parser de fases existía **porque el orquestador no podía decidir**: el
prompt de `chat.go` terminaba pedirle al humano que escribiera `/ejecutar` o
`REQ-XX`. La doc tenía razón.

## Decision

### 1. Una sesión por chat, reutilizada

El orquestador conversacional corre en **una sola sesión**, no en una por
mensaje. El identificador lo genera el provider y lo persiste el harness; el
harness posee el ciclo de vida (abrir, persistir, reutilizar, degradar) y el
provider posee el identificador de su sesión.

Contrato, en `run_flow.ProviderRequest` / `run_flow.ProviderResponse`:

- `SessionID` — vacío en el primer turno; el provider responde con el id que
  abrió.
- `History []Turn` — los turnos anteriores. Un provider con sesión del lado del
  servidor la ignora y sigue la suya; uno que no la tiene la necesita para
  mantener el hilo.
- `ProviderResponse.SessionID` y `ProviderResponse.SessionResumed`.

Dos mecanismos según lo que el provider pueda:

| Provider | Sesión | Mecanismo |
|---|---|---|
| `claude` | del provider | `--session-id <uuid>` al abrir, `--resume <uuid>` al seguir |
| `minimax`, `gemini` | del harness | replay del historial en la petición |
| `antigravity` | ninguna | degradación declarada: no se verificable desde el repo |

### 2. El orquestador usa el modelo configurado

El turno conversacional resuelve su modelo desde la asignación de roles
(`OrchestratorModel`), como el flujo formal. Nada de provider ni modelo
fijados en el código.

### 3. Se retiran los atajos de fase

`/plan <tarea>` y `/ejecutar` **se eliminan**. La fase la decide el
orquestador. `REQ-XX` queda como la entrada explícita al flujo formal: no es
un comando de fase, es el identificador del requerimiento.

`/plan approve`, `/plan changes` y `/plan reject` **se quedan**: no disparan
trabajo, registran la aprobación humana sobre un artefacto persistido. Para un
harness gobernado, "¿aprobó la persona?" tiene que ser inequívoco y
atribuible; el lenguaje natural es mal testigo.

El retiro se aplica **después** de que la sesión funcione. Antes, el humano se
quedaría sin forma de abrir un flujo formal.

### 4. Fuera de alcance

Que el orquestador abra el flujo por su cuenta, sin que el humano escriba
`REQ-XX`, es la superficie de herramientas del harness (`delegate`,
`next_task`) y es territorio de ADR 0011.

Sellar el turno conversacional como un `StepRecord` tampoco: la lineage es por
corrida, no por conversación.

## Consequences

### Gains

- El orquestador recuerda: el hilo deja de perderse entre turnos y sobrevive
  al cierre del chat (el id de sesión se persiste en `.pandorx/pandorx.db`).
- El orquestador puede leer el proyecto: el provider configurado es el del rol,
  y un CLI como Claude Code materializa skills y MCP (`--add-dir`,
  `--mcp-config`).
- El modelo del orquestador deja de estar fijado en el código: cambiar la
  configuración de roles ahora cambia la conversación.
- La fase deja de ser un vocabulario que el humano tiene que memorizar.

### Costs & Risks

- **Dos mecanismos, no uno.** Un provider con sesión y uno sin ella siguen
  rutas distintas. El harness lo unifica: siempre manda el historial, cada
  adapter usa lo que puede.
- **El replay del historial crece sin cota.** Un provider HTTP recibe los
  turnos anteriores en cada turno: el prompt y el costo crecen. El harness
  acota el historial reenviado y lo dice en el chat, en vez de dejar que el
  costo crezca sin que nadie lo note.
- **Una sesión es un handle sobre una conversación.** Se persiste ligada al
  workspace, no se imprime completo en los logs y no viaja entre workspaces.
- **El `--resume` puede fallar** si el store del provider se borró. El adapter
  no reintenta en loop: devuelve la sesión vacía y el chat lo dice.
- **Se retira un comando que el humano ya usaba.** `/ejecutar` y
  `/plan <tarea>` desaparecen; `REQ-XX` queda. Es una regresión funcional
  momentánea y deliberada, y su evitarla depende de que la sesión funcione
  primero.
- **El flujo formal también abre sesiones con nombre.** El adapter de Claude
  no distingue un turno conversacional de un paso de flujo: los dos llegan sin
  `SessionID`, y el adapter abre una sesión para los dos. El servicio del flujo
  no cambió y la lineage tampoco; lo que cambia es que las sesiones de Claude
  del flujo formal quedan direccionables en vez de anónimas. Si molesta, la
  distinción es un campo más en el contrato del puerto.

## Open questions

1. ¿Debe el historial acotado resumirse en vez de truncarse? Hoy se trunca.
2. ¿Quién decide el tope de turnos reenviados: el harness, el provider o el
   rol configurado?
3. La conversation persists pero no se lista: ¿el chat debe rehidratarla al
   reabrir, o solo la sesión del provider?

## Out of scope for this ADR

- Concurrencia de N agentes en una sesión (ADR 0011).
- Streaming token a token.
- Sellar el turno conversacional como `StepRecord` de la lineage.
- Aplicar `ToolAllowlist` a los providers: hoy el campo existe y no llega a
  ningún CLI.
