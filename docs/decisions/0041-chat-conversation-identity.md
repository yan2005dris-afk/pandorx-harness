# ADR 0041: La conversación de chat tiene identidad por tarea y los mensajes conservan su identidad y orden

- **Status:** Proposed (para aprobación humana; sin implementación)
- **Date:** 2026-12-18
- **Deciders:** Pandorx project owner
- **Work item:** `chat-sessions-a37` (A37.2 restante, épica #71)
- **Related:** ADR 0011 (chat y agentes concurrentes, propuesta), ADR 0013 (sesión persistente del orquestador), ADR 0016 (PDD), ADR 0033 (revisión y autoridad de tarea), ADR 0034 §9 (manifiesto de contexto), ADR 0039 (aprobaciones de refinamiento), ADR 0040 (ExecutionRun); A35 (#69), A36 (#70), A45 (#79), A46 (#80)
- **Extiende:** ADR 0013 (la sesión del orquestador) y ADR 0039 D6 (la propuesta se liga a su conversación), sin cambiar el ledger de aprobaciones ni la autoridad de tarea.

## Contexto

La auditoría A37.1 ([`docs/architecture/chat-sessions-a37.md`](../architecture/chat-sessions-a37.md))
encontró una sesión de chat por workspace, mensajes con identidad de trabajo
opcional y un handle de proveedor único. Después se mergearon A37.2 (#170), que
estabilizó el orden `(created_at, id)` y añadió el payload v2, y A33-A36. La
re-auditoría confirma que:

- `tasks.chat_session_id` y `Lineage.ChatSessionID` se escriben en la proyección
  de aprobaciones, pero apuntan a la única conversación del workspace
  (`internal/pdd/app/refinement/projection.go:139-140`;
  `cmd/pandorx/setup_flow.go:93`).
- `ChatMessage.TaskID`/`LineageID` existen y la TUI los reenvía, pero ningún
  llamador los llena (`cmd/pandorx/setup_chat.go:188-194`;
  `internal/orchestration/adapters/tui/chat_conversation.go:146,191`).
- El orden es total pero no monótono: el desempate es un id aleatorio y
  re-guardar mueve `created_at`
  (`internal/chat/adapters/sqlite/chat_repository_sqlite.go:70-76,147-193`).
- `execution_runs` referencia al lineage, no a la conversación
  (`internal/shared/platform/sqlite/schema_workspace.go:401-430`), y el flujo de
  la TUI no crea un run (`cmd/pandorx/setup_flow.go:85-96`).

Este ADR fija las decisiones irreversibles de identidad, orden y migración. No
implementa nada; las unidades están en
[`pdd/progress/chat-sessions-a37.md`](../../pdd/progress/chat-sessions-a37.md).

## Decisión

### D1. Una conversación se identifica por (workspace, alcance de trabajo)

El id de sesión es determinista desde `(workspace, scope)`: `scope` vacío es el
hilo general con el id actual `cs_<sha256(workspace)[:8]>` sin cambios, y
`scope = task:<task_id>` deriva de `workspace + "\x00" + scope`.

Un run **no** es un alcance de conversación: un `ExecutionRun` es una ejecución
autorizada de una revisión de tarea (ADR 0040) y puede repetirse; la
conversación de la tarea sobrevive a sus runs y los mensajes del run se
atribuyen por `lineage_id`. Una sesión por run fragmentaría el hilo en cada
intento o reautorización.

### D2. El hilo del workspace es el alcance vacío y no se reescribe

La sesión existente `cs_<sha256(workspace)[:8]>` sigue siendo válida y legible
como conversación general. Las sesiones de tarea se crean de forma perezosa,
cuando una tarea se vuelve activa en el chat. No se renombra la sesión vieja, no
se mueven sus mensajes y no se le inventa una tarea: los mensajes históricos no
llevan identidad y atribuirlos sería inventarla.

### D3. La identidad de trabajo de un mensaje es opcional y la posee el llamador

Cada mensaje puede llevar `task_id` y `lineage_id` opacos. El store los persiste
tal cual y **nunca** los inventa, completa o corrige. No se añade `run_id`: el run
se alcanza por `execution_runs.lineage_id` o `Lineage.ExecutionRunID` (ADR 0040),
y una tercera copia podría contradecir a las otras dos. La identidad durable del
mensaje sigue siendo `(session_id, id)`; la identidad ausente es un estado
legítimo, no un error.

### D4. El orden es una secuencia monótona por sesión asignada por el store

Cada mensaje recibe, en la misma transacción que lo inserta, una secuencia
estrictamente creciente dentro de su sesión. `created_at` queda como procedencia
temporal, no como criterio de orden. Re-guardar un mensaje existente conserva su
secuencia. Los lectores ordenan por secuencia y nunca por el id aleatorio; un
mensaje sin secuencia (payload previo o binario viejo) se ordena por
`(created_at, id)` en su propio grupo. Razones: dos mensajes del mismo turno
pueden compartir timestamp, el id aleatorio puede invertir el orden de inserción
y un límite debe cortar lo más reciente sin cargar toda la conversación.

### D5. Se persiste por los puertos existentes, sin segundo store

La identidad y la secuencia se añaden al dominio de `internal/chat` y a
`ChatRepositorySQLite`, que ya implementa los puertos de `send_message` y
`manage_session`; la TUI sigue usando su puerto `Conversations` como frontera. No
se crea otra base, otro servicio de conversaciones ni otra tabla de mensajes.
`manage_session` y `send_message` siguen siendo los servicios de aplicación; si
la TUI debe pasar por ellos es una unidad aparte, no una condición de A37.2.

El handle del proveedor sigue siendo un string opaco por conversación, sin
provider ni modelo en la clave. La separación entre sesión del proveedor, IPC y
terminal es A45.1; este ADR solo exige que la persistencia no decida el
comportamiento del proveedor ni al revés.

### D6. La migración es aditiva y verificable

- Los payloads nuevos son `pandorx.chat/v3` (identidad en la sesión); los
  lectores aceptan v1, v2 y v3. Un payload existente no se reescribe in place.
- La secuencia se añade con una migración de workspace v19 -> v20, idempotente y
  con el backup existente, y se rellena para las filas históricas desde su orden
  actual `(created_at, id)`. Los binarios viejos ignoran la columna; sus filas sin
  secuencia se leen con el fallback de D4.
- La verificación abre una base previa con sesiones y mensajes legacy,
  comprueba que ids y payloads se leen igual, que una sesión de tarea nueva no
  colisiona y reporta, sin borrar, lo que no se puede atribuir.

Razones: A37 exige "migración y compatibilidad de sesiones existentes
verificadas"; el workspace ya tiene migraciones versionadas y backups, y la
lectura legacy ya está probada.

### D7. Gobernanza

Ningún código cierra issues de GitHub y no se añade superficie MCP. La épica #71
se cierra por decisión humana. La retención o redacción de contenido no se
resuelve aquí.

## Consecuencias

- Una tarea puede tener su hilo sin perder el hilo general existente.
- Los mensajes nuevos son atribuibles a tarea y lineage; los viejos quedan
  explícitamente sin atribución, y `tasks.chat_session_id` no se reescribe.
- El orden deja de depender del reloj del llamador o del azar del id; aparece una
  migración de workspace y una columna, no un segundo store.
- El flujo formal todavía necesita persistir sus turnos (WU2) para no perder la
  conversación al reabrir.

## Alternativas consideradas

1. **Solo etiquetar mensajes en el hilo del workspace.** Rechazada como modelo único: no cumple "conversación por tarea" y mezcla contextos del proveedor; el hilo general se conserva como alcance vacío.
2. **Una sesión por run.** Rechazada: fragmenta el hilo por intento y el run ya tiene identidad en A36.
3. **Un segundo store de conversaciones.** Rechazada: la SQLite del workspace ya persiste sesiones y mensajes.
4. **Ordenar por `(created_at, id)` o por `rowid`.** Rechazada: el primero no es monótono por inserción y el segundo no es explícito ni estable ante mantenimiento de la base.
5. **Añadir provider/modelo a la sesión de chat.** Diferida a A45.1.

## Fuentes

- `docs/architecture/chat-sessions-a37.md` (auditoría A37.1 y re-auditoría).
- `internal/{chat/domain,chat/adapters/sqlite,chat/app/manage_session,chat/app/send_message,orchestration/adapters/tui,orchestration/app/run_flow,orchestration/domain,pdd/app/refinement,pdd/adapters/sqlite,shared/platform/sqlite}/`; `cmd/pandorx/{setup_chat.go,setup_flow.go,setup_cmd.go}`.
- ADR 0011, 0013, 0016, 0033, 0034, 0039 y 0040.
