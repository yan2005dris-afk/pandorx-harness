# Contexto y paquetes reproducibles (A42): re-auditoría y unidades restantes

- **Estado:** Propuesta de auditoría (sin código de producción; el contrato nuevo se propone en [ADR 0045](../decisions/0045-context-reproducibility.md))
- **Fecha:** 2026-12-18
- **Base observada:** `origin/develop` en `6c140e7` (worktree `a42-context-packages-audit`, rama `feat/a42-context-packages-audit`)
- **Épica:** [#76 - A42 Contexto y paquetes reproducibles](https://github.com/yan2005dris-afk/pandorx-harness/issues/76)
- **Entradas:** [A42.1](context-package-a42.md), [ADR 0034](../decisions/0034-context-package-manifest.md), [A37](chat-sessions-a37.md), [A39](workflows-templates-a39.md), [A41](provider-capabilities-a41.md)
- **Plan y evidencia:** [`pdd/progress/context-packages-a42.md`](../../pdd/progress/context-packages-a42.md)

## Resumen

A42.1 (prompt builder, compactación y presupuesto) y A42.2 (manifiesto versionado)
ya se integraron en `develop` en [#169](https://github.com/yan2005dris-afk/pandorx-harness/pull/169):
`docs/architecture/context-package-a42.md` y `docs/decisions/0034-context-package-manifest.md`.
Esta re-auditoría no repite ese inventario: lo corrige donde la base cambió
(77 commits entre `98f4c98` y `6c140e7`) y se concentra en lo que falta para que
un paquete sea reproducible: identidad por hash, procedencia sin contenido,
historial fiel, compactación con invariantes y ventana respetada.

A42.1 y A42.2 se descartan como unidades pendientes; la implementación del
contrato y las invariantes quedan como A42.3-A42.7. No se propone cablear
`context_mgmt/app/*` ni cache breakpoints.

## 1. Qué cambió desde la auditoría A42.1

La auditoría A42.1 observó `98f4c98`. Desde entonces se integraron A37 WU1-WU4,
A39 WU1-WU3, A41 WU1-WU3 y unidades de A33-A36. Correcciones relevantes:

- **Turnos formales persistidos.** La TUI guarda el turno del usuario y los del
  flujo formal (`internal/orchestration/adapters/tui/chat_conversation.go:338-362`;
  `chat_turns.go:64-75`), con secuencia por sesión (ADR 0041 D4;
  `internal/chat/adapters/sqlite/chat_repository_sqlite.go:99-104,151-180`):
  A42.1 no podía verlo.
- **`SessionContinuity` se consume, pero solo en dos rutas.** A41 WU3 añadió
  `chooseSessionPath` y el replay de planner y worker delegado
  (`internal/orchestration/app/run_flow/service.go:2385-2466,1468-1475`;
  `run_delegated.go:686-696`; ADR 0044 D8).
- **Declaraciones de proveedor corregidas** (A41 WU1):
  `internal/orchestration/adapters/providers/*/capabilities.go`.
- **El resto de A42.1 se sostiene en el tip:** `context_mgmt/app/*` sin
  consumidor, `send_message` sin cablear, replay acotado por mensajes,
  `PromptHash` como hash de entrada y cuatro estimadores de tokens.

## 2. Construcción del contexto

La ruta de flujo sigue concatenando por rol, sin ensamblador común: orchestrator
y planner prependen perfil y memoria (`service.go:1241-1256,1312-1326`);
implementer y corrección, memoria (`:1766-1778,2100-2112`); reviewer, el mandato
de la lente (`review_lenses.go:78-84,134-141`). La sustitución es un pase de regex
que deja literal un placeholder desconocido (`service.go:2500-2512`), y `toMap`
solo define una variable con valor (`types.go:186-212`). El chat compone
`conversationalPrompt` + frase de capacidad y envía el historial como mensajes
separados (`tui/chat_conversation.go:53-55,65-84,164-168`; `cmd/pandorx/setup_chat.go:86-96`).

## 3. Empaquetado y reproducibilidad

- **No hay implementación del manifiesto.** `pandorx.context_package/v1` solo
  aparece en el ADR 0034 y su plan. `pandorx code lookup ContextPackage` devuelve
  `count: 0`; no hay tipo, ensamblador, validador ni fixture en Go.
- **Lo durable por llamada es disperso.** El lineage fija la plantilla de A39
  (`internal/orchestration/domain/lineage.go:40-45,397-433`), la conversación
  (`:52-56`), las revisiones del plan (`:229-244`) y los eventos de memoria
  (`:134-136`). `StepRecord` guarda proveedor, modelo, `PromptHash`, salida,
  tokens/costo con flags y sesión (`internal/orchestration/domain/receipt.go:87-121`).
- **La procedencia no reconstruye el prompt.** `BuildStepRecord` asigna
  `PromptHash = inputHash` (`run_flow/step_record.go:11-38`), y `inputHash` es la
  salida previa o la referencia (`service.go:913,927,1004,1070,1200`); solo el
  plan review hashea su prompt (`:1695`). El texto no se persiste y no hay
  procedencia por bloque.
- **Fixtures.** El único golden de contexto es el manifiesto de plantillas de A39
  (`run_flow/testdata/flows/manifest.golden.json`); A37 aporta un SQLite v19
  (`internal/chat/adapters/sqlite/testdata/workspace_v19_chat.sql`). No hay
  fixture dorado de prompts ni del paquete.
- **Precedentes de hash canónico:** `FlowSpec.CanonicalHash`
  (`orchestration/domain/flow.go:380-387`), `ExecutionRun.CanonicalRequestHash`
  (`project/domain/execution_run.go:112-140`) y `ConversationID`
  (`chat/domain/chat.go:51-64`).

## 4. Compactación

`compact_context` implementa umbral al 70 %, anclas y resumen
(`internal/chat/app/compact_context/service.go:54-63,97-123,166-218`;
`strategy.go:32-48,67-156`). Sus problemas verificables:

- **Es aditiva, nunca reemplaza.** `send_message.maybeCompact` persiste el resumen
  como mensaje system nuevo (`send_message/service.go:186-196`); el puerto no
  tiene borrado ni reemplazo por rango (`send_message/ports.go:18-35`) y el único
  delete es de la sesión entera (`chat_repository_sqlite.go:326-340`). El
  historial original sigue en la lectura siguiente: la compactación no reduce el
  contexto, lo aumenta.
- **Pierde identidad y turnos.** El resumen conserva rol y 80 caracteres por
  mensaje (`compact_context/service.go:220-231`), sin ids, secuencia ni hash. Las
  anclas son system, el último user y textos con palabras clave (`:97-123`); un
  turno formal assistant (plan, decisión, resultado) puede descartarse.
- **No verifica el resultado.** No hay re-chequeo tras compactar; `compact`
  devuelve `Triggered: true` aunque no hubiera nada que resumir (`:198-205`), y el
  estimador usa conteos del proveedor cuando existen (`:42-52`), así que el mismo
  historial dispara distinto según quién lo respondió.
- **No está cableada.** `send_message` y `manage_session` solo se construyen en
  tests; la TUI no tiene `/compact` ni compactor (`rg -i compact` en
  `internal/orchestration/adapters/tui` y `cmd/pandorx` solo encuentra banner y
  plan JSON compactos).

## 5. Reconstrucción de historial (A41 WU3)

`chooseSessionPath` decide reanudar o reenviar según la capacidad declarada
(`run_flow/service.go:2403-2408`), pero:

- **Solo cubre planner y worker delegado.** Orchestrator, implementer,
  corrección, reviewer y plan review invocan sin `SessionID` ni `History`
  (`service.go:1394,1696,2118`; `review_lineage.go:222`).
- **El replay es sintético.** `replayPlannerHistory` y `replayWorkerHistory`
  inventan el turno user (la tarea o "Continue the work…") y reutilizan solo la
  salida sellada (`service.go:2412-2456`); no conservan el prompt real, las
  findings ni el contexto de corrección.
- **Se acota por turnos, no por tokens.** `boundTurns` corta los últimos 20
  elementos (`:2458-2466`): puede empezar por un assistant y no mide costo.
- **La TUI envía ambos.** Pasa `SessionID` y `History` siempre y cada adaptador
  decide (`chat_conversation.go:164-168`; `run_flow/port.go:201-212`): ADR 0044
  D8 no se aplica en esa ruta.

## 6. Ventana de contexto (`MaxContextTokens`)

`ModelCatalogEntry.MaxContextTokens` existe y se valida
(`internal/governance/domain/config.go:56-61,282`; `catalog.go:265-730`), pero:

- **Solo lo consume la compactación no cableada.** `resolveMaxContextTokens` lo
  lee en `send_message` (`send_message/service.go:140-152`) y decide con el modelo
  del **orchestrator** (`:163`), aunque cada paso corre con otro modelo.
- **La ruta viva no lo consume.** `RunFlowRequest` no tiene ventana ni
  presupuesto de contexto (`run_flow/types.go:12-120`), ningún proveedor la
  recibe y el replay de la TUI se acota por 20 mensajes
  (`chat_conversation.go:37-42`). Un prompt que excede la ventana falla en el
  proveedor, sin error tipado ni reserva de salida.
- **Donde hay presupuesto, es post-hoc y parcial.** El gate de tokens/costo corre
  solo en el loop de corrección (`service.go:1162`;
  `gates/token_budget_gate.go:26-73`); memoria se capa en 1200 por puerto y
  750/1000 en el CLI (`run_flow/port.go:85-86`; `cmd/pandorx/main.go:148-151,226-227`),
  y el conocimiento técnico se añade después sin tope
  (`cmd/pandorx/main.go:171-187`; `adapters/docretriever/composite.go:47-76`).

## 7. Brechas

| ID | Brecha | Evidencia | Impacto | Dueño |
|---|---|---|---|---|
| G1 | El manifiesto A42.2 no existe en código ni tiene fixture | ADR 0034; `code lookup ContextPackage` = 0 | No se puede reproducir ni validar un paquete | A42.3 |
| G2 | La procedencia no incluye plantilla, turnos ni hashes por bloque | `step_record.go:11-38`; `service.go:913,927,1004,1070,1200,1695` | Un prompt no se reconstruye | A42.3 |
| G3 | La compactación es aditiva y pierde identidad y turnos formales | `send_message/service.go:186-196`; `ports.go:18-35`; `compact_context/service.go:166-231` | Pérdida silenciosa; el presupuesto no baja | A42.5 |
| G4 | El replay no conserva identidad ni rol y se acota por mensajes | `tui/chat_conversation.go:65-84`; `setup_chat.go:209-254`; `run_flow/service.go:2458-2466` | Hilo irreproducible; system como user | A42.6 |
| G5 | A41 WU3 solo cubre planner y worker delegado | `service.go:1468-1475`; `run_delegated.go:686-696`; llamadas en `1394,1696,2118` | Reanudación inconsistente por rol | A42.6 |
| G6 | `MaxContextTokens` no se consume en la ruta viva y usa el modelo del orchestrator donde se consume | `send_message/service.go:140-163`; `run_flow/types.go:12-120` | Se excede la ventana sin error claro | A42.4 |
| G7 | Presupuestos sin dueño único: conocimiento sin tope, gate solo en corrección, cuatro estimadores | `cmd/pandorx/main.go:171-187`; `service.go:1162`; `context_mgmt/*` | Bypass y doble conteo | A42.4 |
| G8 | `previous_output` polimórfico y placeholders desconocidos filtrados | `service.go:2085-2100,2500-2512`; `types.go:186-212` | Plantillas no reproducibles | A42.7 |

## 8. Contraste con otras épicas

| Épica | Qué posee | Qué A42 consume | No se re-audita |
|---|---|---|---|
| A37 | Identidad de conversación y mensaje, orden por secuencia, turnos formales (ADR 0041) | El historial ordenado y con identidad que el paquete referencia | El modelo de datos del chat |
| A39 | Identidad `(schema, name, version)` + hash canónico y pin en el lineage (ADR 0043) | `FlowIdentity` + hash como procedencia del bloque de plantilla | La carga y validación de plantillas |
| A41 | Declaración de capacidades del adaptador y elección de sesión (ADR 0044) | `SessionContinuity` para decidir resume/replay | La veracidad de las declaraciones |

## 9. Disposición de las unidades candidatas

- **A42.1 y A42.2 - Entregadas.** Integradas en #169 (auditoría y ADR 0034). No se reabren: esta re-auditoría las corrige y la implementación es A42.3.
- **A42.3 - Necesaria.** Ensamblador del paquete en la ruta viva (M1-M2), con fixture dorado y prompts byte-idénticos.
- **A42.4 - Necesaria.** Dueño único de presupuestos, tope de conocimiento y `MaxContextTokens` del modelo real con error tipado.
- **A42.5 - Necesaria.** Compactación con invariantes: turnos formales e identidad preservados, resumen con procedencia y reemplazo por rango, presupuesto verificado después.
- **A42.6 - Necesaria.** Historial en todas las rutas y replay desde lo persistido, con identidad y tope por tokens.
- **A42.7 - Necesaria, diferible.** Variables tipadas y `previous_output` como referencia (M4), tras M1-M3.
- **Descartadas:** cache breakpoints (sin consumidor); cablear `context_mgmt/app/*` (ADR 0034 lo deja a otra unidad y no hay evidencia de que el builder sea lo que la ruta necesita); un segundo store de contexto (el lineage y el chat ya lo son); matriz de capacidades por modelo (A41); lifecycle de la sesión (A45).

## 10. Riesgos

- **R1 - Reproducir sin fijar primero.** Derivar el manifiesto del prompt ya concatenado documenta el accidente; M1-M2 deben comparar bytes.
- **R2 - Compactación que empeora el contexto.** Reemplazar por rango sin verificar el total puede subirlo; la WU mide antes y después.
- **R3 - Replay inventado.** Solo se reenvía lo persistido; lo demás se marca `degraded`.
- **R4 - Ventana con el modelo equivocado.** Se resuelve por el modelo del step.
- **R5 - Doble conteo o número de ADR ocupado.** Un contador y una atribución por bloque; si otra rama toma 0045, se renumera.

## 11. Límites

Auditoría de código, documentos y tests en `6c140e7`, solo lectura; no se ejecutaron proveedores, CLIs reales, workers ni tests, y las citas de tests son referencias de fuente, no resultados observados. No se abrieron bases del usuario ni se midieron tokens reales: los presupuestos son constantes de código o declaraciones del catálogo. `pandorx code lookup` no indexa este worktree (`count: 0` incluso para `CompactService`, que existe), así que la búsqueda se completó con `rg` y lectura directa. `context-package-a42.md` sigue siendo el inventario detallado de A42.1; este documento solo lo actualiza y decide lo que queda.
