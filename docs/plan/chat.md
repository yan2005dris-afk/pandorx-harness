# Plan de chat en Studio

Estado: **propuesta pendiente de aprobación humana**. No se escribe código de
producción hasta que se apruebe.

## Objetivo

Chat propio en Studio que usa la misma cuenta y configuración que el CLI: el
usuario elige el agente (rol), puede continuar una conversación existente o
crear una nueva, y ve la respuesta en streaming de tokens. La UI no posee
lógica de negocio: el turno lo ejecuta el harness y Studio solo llama al broker.

## Decisiones aprobadas por el humano

- El turno se ejecuta como en el CLI (broker en proceso), no como Job durable.
- Selección de agente por rol; **orchestrator primero** y el resto después.
- Streaming de tokens real, no la salida cruda del proceso.
- Se pueden crear conversaciones nuevas desde Studio.
- Los roles se mostrarán dentro de Proveedores cuando exista su lectura.

## Punto de partida (verificado)

- El turno conversacional de la TUI vive en `internal/cli/setup_chat.go`
  (`setupOrchestrator`): resuelve rol → modelo del catálogo → proveedor →
  capacidades → sesión del proveedor, y persiste con `internal/chat`.
- El contrato de proveedores (`internal/provider.Provider`) solo tiene
  `Complete`; no hay streaming de tokens. Los proveedores son CLIs.
- Hay 11 proveedores declarados en `internal/config` (`claude`, `gemini`,
  `openai`, `minimax`, `mcode`, `antigravity`, `codex`, `opencode`, `junie`,
  `ollama`, `devin`), cada uno con su adapter.
- El broker ya sirve lecturas de Studio y el protocolo JSON-RPC admite
  notificaciones (`jobs/event`), así que hay sitio para deltas de chat.
- Las conversaciones se guardan por ámbito (`TaskID`/`LineageID`) y se pueden
  crear con `EnsureSession`.

## Arquitectura propuesta

```
Studio (React) ── Call.ByName ──▶ WorkspaceService / ChatService (Go)
                                        │
                                        ▼
                              broker IPC (en proceso)
                                        │
                    ┌───────────────────┴───────────────────┐
                    ▼                                       ▼
        chat/send · chat/cancel                  notificaciones chat/delta
                    │                                       ▲
                    ▼                                       │
        servicio de turno conversacional ── StreamingProvider
        (extraído de internal/cli)            (puerto opcional)
                    │
                    ▼
        internal/chat (persistencia) + provider adapters
```

- **Servicio de turno**: se extrae la lógica de `setupOrchestrator` a un paquete
  reutilizable (p. ej. `internal/chat/turn`) con su propio contexto, límites y
  persistencia. La TUI pasa a usarlo sin cambiar comportamiento.
- **Puerto de streaming**: interfaz opcional `StreamingProvider` con
  `CompleteStream(ctx, req, onDelta)`; el adaptador que no la implemente usa
  `Complete` y emite un único delta final. Matriz inicial: solo los proveedores
  cuyo CLI emite eventos de tokens de forma documentada.
- **Contrato del broker**: `chat/send` (rol, ámbito de conversación o id de
  conversación, mensaje), `chat/cancel` y notificaciones `chat/delta`
  (texto incremental), `chat/done` (mensaje final, uso y coste) y `chat/error`
  (error tipado). El historial se acota como en las lecturas (máx. 500 mensajes).
- **Persistencia**: el mensaje del usuario y el del asistente se guardan con
  `internal/chat` en la misma sesión; una conversación nueva se crea con
  `EnsureSession` para el ámbito elegido.
- **Seguridad y límites**: las claves API nunca cruzan al frontend; timeout por
  turno (2 min como la TUI), cancelación explícita, historial acotado y coste
  devuelto en `chat/done` para mostrarlo.

## Fases (un PR por fase)

| PR | Alcance | Criterios de aceptación |
|---|---|---|
| 6.1 | Extraer el turno conversacional a un servicio reutilizable | TUI con el mismo comportamiento; tests del servicio; `go test ./...` verde |
| 6.2 | Puerto `StreamingProvider` + adapter del proveedor del orchestrator que soporte streaming, con fallback | Tests de deltas y de fallback; sin cambios de protocolo |
| 6.3 | Broker `chat/send`, `chat/cancel` y notificaciones | Tests de protocolo: deltas, done con uso/coste, cancelación, error, historial acotado |
| 6.4 | UI de Chat en Studio: selector de agente (orchestrator), nueva conversación o existente, composer, deltas en vivo, cancelar | Build/tests verdes; probado en la ventana Wails |
| 6.5 | Roles restantes (planner, implementer, reviewer) y lectura de Proveedores/roles | Selector completo; sección Proveedores con mapeo rol → modelo resuelto |

Cada PR debe medir ≤600 líneas contadas; si una fase se excede, se divide.

### Matriz de streaming por proveedor (fase 6.2)

`StreamingProvider` es un puerto opcional: el turno usa `CompleteStream`
cuando el adapter lo implementa y el consumidor pide deltas; si no, usa
`Complete` y el consumidor recibe un único delta final. Un adapter que
implementa el puerto puede además degradar sin deltas (misma respuesta que
`Complete`) cuando su CLI no emite eventos de tokens.

| Proveedor | Modo | Evidencia |
|---|---|---|
| `claude` | streaming real | `--output-format stream-json --include-partial-messages`: eventos `stream_event` con `content_block_delta`/`text_delta`; el evento `result` cierra con texto, uso y coste. |
| `antigravity` (`agy`) | streaming real | `--output-format stream-json`: `step_update` con `step_type=agent_response` y `text_delta`; el evento `result` cierra con la respuesta completa, sesión y tokens. Los deltas de thinking y de herramientas no se reenvían. |
| `codex` | cae a `Complete` | `codex exec --json` emite JSONL (`thread.started`, `item.completed`, `turn.completed`…), pero el texto del agente llega entero en `item.completed` (`agent_message`) y el adapter solo proyecta ese evento; no hay delta de texto documentado en el adapter ni en la captura de referencia. |
| `opencode` | cae a `Complete` | `opencode run --format json` emite NDJSON con `part.text` por paso (texto completo del paso con marcas de inicio/fin, no fragmentos); el adapter ya acumula esos textos, pero el formato no documenta un evento de delta incremental. |
| `junie` | cae a `Complete` | `--output-format json-stream` emite sesión, pasos y resultado; el `LiveWriter` muestra la actividad, pero el texto de la respuesta llega entero en el evento `result`: no hay deltas de tokens. |
| `gemini`, `openai`, `minimax`, `mcode`, `ollama`, `devin` | cae a `Complete` | El adapter no habla un protocolo de eventos de tokens: la respuesta llega completa al terminar el proceso (devin muestra su timeline en el `LiveWriter`, no el texto de la respuesta). |

Implementados en 6.2: `claude` y `antigravity`. El resto se reevalúa cuando su
CLI documente eventos de tokens; el puerto y el fallback no cambian.

## Riesgos

- La forma de streaming depende de cada CLI; puede que algunos proveedores no
  emitan tokens y solo entreguen la respuesta final (fallback aceptado).
- El turno dentro del broker usa las claves del usuario: hay que cuidar el
  timeout, la cancelación y no filtrar credenciales en errores ni eventos.
- Un turno puede ser largo; la UI debe poder cancelar y seguir navegable.

## Decisiones abiertas

- Matriz inicial de proveedores con streaming real: resuelta en la sección
  «Matriz de streaming por proveedor (fase 6.2)».
- ¿El coste se muestra por turno o acumulado por conversación?
- ¿Límite de turnos concurrentes por proyecto (uno como la TUI, o varios)?

## Fase 7: prefijos tipo IDE en el chat

Decisiones del humano: `!` ejecuta de verdad en el workspace (con confirmación, timeout y salida acotada) y su salida se adjunta como contexto del siguiente mensaje; `/` incluye reutilizar sesiones existentes (`/resume` o `/session`) para entrar en una conversación ya iniciada sin crear otra hasta escribir.

| PR | Alcance |
|---|---|
| 7.1 | Lectura `conversations/list` del broker: resumen de sesiones guardadas (identidad, ámbito, fecha y nº de mensajes), cliente y binding de Studio. |
| 7.2 | Ejecución local `!`: método Go de Studio con timeout y salida acotada, modo `!` en el composer con confirmación, bloque de salida y adjunto al siguiente mensaje. |
| 7.3 | Paleta `/`: `/resume` (selector de sesiones existentes), `/nueva`, `/limpiar`, `/cancelar`, `/agente`, `/modelo` y `/ayuda`. |

Límites: `!` solo con proyecto abierto y nunca en navegador; 60 s y 64 KiB de salida; la confirmación muestra el comando exacto. La paleta `/` es UI: no crea ni escribe nada hasta que se envía.

Los comandos (`!` y los nombres tras `/`) son identificadores estables en inglés (`/resume`, `/new`, `/clear`, `/cancel`, `/agent`, `/model`, `/help`); solo se traduce el texto que los rodea mediante el catálogo i18n.
