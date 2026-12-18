# Respuestas y checkpoints humanos (A38.1)

- **Estado:** Propuesta de auditoría (sin código de producción; contrato en [ADR 0042](../decisions/0042-human-checkpoint-answers.md))
- **Fecha:** 2026-12-18
- **Base observada:** `origin/develop` en `a711ff5` (worktree `a38-human-checkpoints-audit`, rama `feat/a38-human-checkpoints-audit`)
- **Épica:** [#72 - A38 Respuestas y checkpoints humanos](https://github.com/yan2005dris-afk/pandorx-harness/issues/72)
- **Entradas:** auditorías [A33](task-identity-a33.md), [A34](task-persistence-a34.md), [A35](versioned-refinement-a35.md), [A36](execution-run-a36.md), [A37](chat-sessions-a37.md); ADR 0032, 0033, 0039, 0040, 0041
- **Plan y evidencia:** [`pdd/progress/human-checkpoints-a38.md`](../../pdd/progress/human-checkpoints-a38.md)

A38 pide las respuestas y checkpoints humanos sin duplicar A35 (aprobaciones
versionadas) ni A37 (conversaciones). "Checkpoint" ya nombra tres cosas: la
pausa durable de un Job, la compuerta del Lineage y la propuesta de
refinamiento. Esta auditoría las separa y contrasta cada acto humano: comentario,
respuesta, aprobación y reanudación.

## 1. Lo que ya existe

### 1.1 La pausa es durable y la pregunta es tipada

- El Job tiene estados propios `needs_input` y `awaiting_review_approval`
  (`internal/project/domain/delegate_job.go:22-23`); el Lineage tiene los
  homónimos (`internal/shared/domain/state.go:52-53`) y transiciones estrictas
  (`:86-111`). Son espejos, no la misma fila.
- La pausa la escribe el worker con CAS sobre `claimed_by + lease_generation +
  lease_expires_at + state='running'`: `PauseNeedsInput` guarda la pregunta y
  limpia el lease (`internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:1199-1233`);
  `PauseAwaitingReview` guarda la salida (`:1237-1258`). La transición está
  autorizada solo al worker (`internal/project/domain/delegate_job_transition.go:36-40`).
- El worker decide la pausa tras delegar (`cmd/pandorx/worker_cmd.go:841-882`):
  `needs_input` exige una pregunta parseable y `awaiting_review_approval` es el
  gate de revisión. En el motor, la pausa persiste el Lineage antes de volver
  (`internal/orchestration/app/run_flow/run_delegated.go:436-455`, `:460-476`).
- La pregunta tipada es `InputQuestion{Question, Options, MultiSelect}` con el
  prefijo `PANDORX_NEEDS_INPUT` (`internal/shared/domain/input_question.go:9-20`);
  el parser valida opciones y el modo de selección (`:22-42`) y la respuesta de
  opciones se serializa como JSON (`:44-59`). `question_details` guarda el JSON y
  `question` el texto (`delegate_job_repository_sqlite.go:1203-1228`).

### 1.2 Rutas de respuesta: responder, aprobar y reanudar no son el mismo acto

| Ruta | Comando | Autorización | Identidad del checkpoint | Idempotencia | Registro durable |
|---|---|---|---|---|---|
| Respuesta CLI | `pandorx job answer <id> --answer/--select` (`cmd/pandorx/job_answer.go:30-90`) | `requireParentOrchestrator` (`:38`) | `step_id + question` por CAS (`internal/project/adapters/sqlite/delegate_child_decisions.go:123-131`) | CAS; sin command ID | `delegation_jobs.user_answer`; evento actor `child_checkpoint` (`:127`) |
| Respuesta interactiva | `pandorx job watch` (`cmd/pandorx/job_cmd.go:209-232`, `:255-299`) | `requireParentOrchestrator` al responder (`:220`) | solo `state='needs_input'` (`delegate_job_repository_sqlite.go:1299-1315`) | CAS; sin command ID | `user_answer`; evento actor `human` (`:1303`) |
| Respuesta IPC | `pandorx job stdio` / broker, método `jobs/answer` (`cmd/pandorx/job_stdio.go:291-346`) | `requireParentOrchestrator` (`:118`) + UID par verificado en el broker (`cmd/pandorx/job_unix_endpoint.go:231-236`) | como la CLI: `step_id + question` (`:316`) | CAS; `request_id` solo se repite en la respuesta (`:346`), no se guarda | `user_answer`; evento actor `child_checkpoint` |
| Respuesta de herramienta | `delegate` con `answer`/`selected_options` (`internal/orchestration/app/delegate/service.go:438-478`) | sin chequeo de delegación en esa rama; sin adaptador de producción cableado | solo estado (`service.go:457`) | CAS; sin command ID | `user_answer`; evento actor `human` |
| Lote de hijos | `pandorx job children <id> --approve/--reject/--resume` (`cmd/pandorx/job_children.go:60-106`) | `requireParentOrchestrator` (`:29`) | `step_id + question` y ledger `delegation_child_decisions` (`delegate_child_decisions.go:18-44`, `:56-94`) | CAS + decisión única por propuesta | `delegation_child_decisions`; evento `child_checkpoint` |
| Aprobación | `pandorx review approve/reject/request-changes <lineage>` (`cmd/pandorx/review_approval_cmd.go:18-133`); `/planner approve/changes/reject` (`internal/orchestration/adapters/tui/chat_commands.go:119-213`); `pandorx run --plan-decision` (`internal/orchestration/adapters/cli/cli_run.go:220-222`) | `requireParentOrchestrator` (`review_approval_cmd.go:75`; `cli_run.go:82`) + claim del ledger | `(lineage_id, plan|review, revision)` (`internal/pdd/domain/approval.go:20-40`) | clave de idempotencia + hash + `UNIQUE` (`internal/pdd/adapters/sqlite/approval_store_sqlite.go:30-89`) | `refinement_approvals` (`internal/shared/platform/sqlite/schema_workspace.go:383-402`) + proyección a la tarea (`internal/pdd/app/refinement/projection.go:30-77`) |
| Reanudación | claim del Job y `Execute` (`cmd/pandorx/worker_cmd.go:661-787`); `--resume <lineage>` (`cmd/pandorx/delegate_cmd.go:98-104`, `:138`) | política de delegación y rol (`worker_cmd.go:620-631`) + lease | Lineage sellado + lease | fencing por `lease_generation` | `delegation_jobs`, `lineages`; continuación de sesión, no respuesta |

- La respuesta humana y el lote de hijos comparten `ResumeInputCheckpoint`, pero
  solo el lote debería ser `child_checkpoint`: una respuesta normal se registra
  con ese actor (`delegate_child_decisions.go:124-127`), no con `human_answer`.
- El journal durable es `delegation_group_events`
  (`schema_workspace.go:228-248`): guarda `from_state`, `state`, `actor`,
  `cause_code`, `lineage_id` y un `detail` acotado a 512 bytes
  (`internal/project/adapters/sqlite/delegate_job_events_sqlite.go:18-39`), sobre
  campos de `DelegateJobEvent` (`internal/project/domain/delegate_group.go:56-76`).
  Actores y causas son constantes (`:9-35`); no hay identidad de persona.
- Un comentario o mensaje no decide: el chat conversacional no es un comando y
  ADR 0039 D2 lo excluye explícitamente. La TUI solo decide el plan con una
  acción `/planner` explícita (`chat_commands.go:165-213`).

### 1.3 Reanudación: qué se conserva y qué se vuelve a ejecutar

- Tras la respuesta, el Job vuelve a `queued` y se arranca un runner
  (`cmd/pandorx/job_answer.go:56`; `job_cmd.go:230`; `job_stdio.go:335-346`).
- El worker que lo reclama reabre el worktree del checkpoint de entrada y
  reutiliza los pasos ya sellados (`cmd/pandorx/worker_cmd.go:661-681`); el
  motor verifica que el checkpoint pertenece al Job, que el workspace no cambió
  y cuenta los pasos existentes sin repetirlos
  (`run_delegated.go:379-398`). Después vuelve a invocar al implementador con la
  respuesta añadida a la tarea (`worker_cmd.go:763-766`) en la sesión
  continuada; si vuelve a preguntar, se crea una pausa nueva (`run_delegated.go:448-454`).
  "No re-ejecuta trabajo ya hecho" significa que no repite pasos sellados ni
  decisiones aplicadas, no que el rol no hable otra vez.
- La aprobación de revisión se reanuda en primer plano, no por el worker:
  `resumeDelegatedReview` carga el Lineage, reclama la aprobación idempotente y
  corre las lentes o la corrección (`internal/orchestration/app/delegate/service.go:772-916`);
  el Job se resuelve administrativamente con `ResolveSuspendedJob`
  (`delegate_job_repository_sqlite.go:1260-1296`; `service.go:1067-1078`).
  La aprobación del plan corre por el mismo motor en la TUI/CLI
  (`internal/orchestration/app/run_flow/service.go:738-861`).
- `pandorx delegate --resume <lineage>` continúa una sesión de worker existente;
  no responde una pregunta y no se puede combinar con otra reanudación
  (`internal/orchestration/app/delegate/service.go:160-171`).

### 1.4 Aprobaciones (A35) y estado de tarea (A34)

- La aprobación no es una respuesta: es un comando explícito sobre una revisión
  inmutable de propuesta. `refinement.Claim` decide quién ejecuta y un reintento
  devuelve la fila guardada sin re-ejecutar
  (`internal/pdd/app/refinement/ledger.go:13-66`); el proyecto aplica markdown
  autoritativo y espejo SQLite con CAS (`projection.go:30-77`).
- `refinement_approvals` guarda propuesta, decisión, feedback, clave, hash y
  estado, pero **ninguna identidad de quién decidió** (`approval.go:132-145`).
- La tarea A34 tiene `status` (`plan|progress|review|done`) y `revision`
  (`schema_workspace.go:344-358`; `internal/pdd/app/board/board.go:19-31`). La
  pausa de un Job no se proyecta al tablero: solo la aprobación aplicada
  actualiza `status`, `review_verdict`, `lineage_id` y `revision`
  (`projection.go:126-157`). Es correcto por diseño: una pausa no es un estado
  de la tarea; el estado de la ejecución vive en Job/Lineage y `pandorx status`
  lo muestra (`cmd/pandorx/status_watch.go:45-82`).

### 1.5 TUI: qué checkpoint puede mostrar

- `REQ-XX: ...` inicia el flujo formal y `/planner ...` lo inicia o decide el plan
  (`internal/orchestration/adapters/tui/chat_update.go:13-19`, `:98-129`;
  `chat_commands.go:119-149`).
- La TUI solo modela el plan pendiente: `PendingPlan` con lineage, revisión y
  tarea (`internal/orchestration/adapters/tui/chat.go:80`, `:98-107`), se
  persiste/renderiza al recibir el plan (`chat_update.go:155-195`) y se recupera
  por conversación y tarea (`cmd/pandorx/setup_flow.go:136-169`).
- No hay superficie para una pregunta del implementador ni para aprobar una
  revisión: `RequirementResult` solo lleva `AwaitingPlanApproval`
  (`internal/orchestration/adapters/tui/model.go:211-221`) y `setupFlowRunner`
  no pasa `ReviewJobID` al flujo (`cmd/pandorx/setup_flow.go:92-103`), que es la
  condición de la pausa `needs_input` (`run_delegated.go:435`). El asistente de
  las 8 etapas es onboarding, no un checkpoint humano.

## 2. Qué falta

| ID | Hueco | Evidencia | Impacto | Dueño candidato |
|---|---|---|---|---|
| G1 | Dos rutas de respuesta no se ligan a la pregunta que responden | `delegate_job_repository_sqlite.go:1299-1315`; `internal/orchestration/app/delegate/service.go:457` | Una respuesta obsoleta puede aplicarse a una pausa nueva si el Job volvió a `needs_input` | A38.2 |
| G2 | No existe `command_id` de la respuesta | `job_answer.go:30-65`; `job_stdio.go:57-66`; `delegate/types.go:43-46` | Un reintento no recupera el resultado; solo lo rechaza el CAS de estado | A38.2 |
| G3 | La respuesta humana se registra como `child_checkpoint` en dos rutas | `delegate_child_decisions.go:124-127` | El journal no distingue una persona de un lote de hijos | A38.2 |
| G4 | No se registra quién respondió | `delegate_group.go:9-14`, `:56-76`; `schema_workspace.go:228-248` | Atribución imposible; el UID verificado del broker no se guarda | A38.2 |
| G5 | La siguiente pausa sobrescribe pregunta y respuesta; el journal no guarda ninguna de las dos | `delegate_job_repository_sqlite.go:1219-1228`; `delegate_job_events_sqlite.go:14-39` | No queda historial del intercambio Q/A anterior | A38.2 (mínimo) |
| G6 | La TUI no puede responder una pregunta del worker ni aprobar una revisión | `model.go:211-221`; `setup_flow.go:92-103` | El checkpoint del worker exige CLI/IPC | A38.3 (propuesta) o Studio |
| G7 | La aprobación no guarda identidad de quien decide | `approval.go:132-145`; `schema_workspace.go:383-402` | Atribución imposible en el ledger de A35 | Deuda de A35, no de A38 |
| G8 | El timeout de ejecución no consume pausas humanas | `delegate_job.go:58-62` | Correcto: una persona no tiene deadline de ejecución | Ninguno |
| G9 | El estado de tarea no refleja la pausa | `projection.go:126-157` | Correcto: la pausa es de Job/Lineage, no de la tarea | Ninguno |

## 3. Unidades candidatas: necesarias o descartables

- **A38.1 - Caracterizar rutas.** Satisfecha por esta auditoría y su matriz
  (§1.2, §2). No requiere issue propia; la evidencia es este documento.
- **A38.2 - Aplicar una respuesta formal idempotente.** Necesaria. Se parte en
  tres WUs ≤600: ligar e identificar la respuesta (G1, G3, G4), command ID e
  idempotencia (G2, G5) y verificación de migración/compatibilidad. Depende de
  A38.1 y de A20 (#46, cerrada).
- **A38.3 - Superficie TUI del checkpoint (propuesta).** Descartable por ahora:
  la TUI no crea checkpoints de worker (G6) y una consola de Jobs pertenece a la
  sesión/IPC (A45) y a los contratos de Studio (A46.2). Si se quiere, se abre
  aparte con esas dependencias; no bloquea A38.2.
- **Aprobaciones de A35.** No se reabren: ya tienen revisión versionada,
  idempotencia y proyección. G7 se documenta como deuda separada.

## 4. Fronteras

A35 posee propuesta y aprobación de plan/revisión y su proyección a la tarea;
A37 posee la conversación y su identidad; A36 posee el run autorizado; A34 el
estado y la revisión de la tarea; A40 la autorización del rol; A46.2 los DTO de
mutación de checkpoint para Studio. A38 posee la **respuesta a la pregunta de un
Job** y la identidad/versionado de esa pausa, sin redefinir las demás.

## 5. Decisiones propuestas

Se proponen para aprobación humana en [ADR 0042](../decisions/0042-human-checkpoint-answers.md):
D1 checkpoint = pausa durable con pregunta tipada e identidad derivada; D2 la
respuesta es un comando durable con `command_id`, digest, autor y fecha; D3
misma clave no reanuda dos veces y checkpoint obsoleto es conflicto tipado sin
mutación; D4 reanudar no re-ejecuta pasos sellados ni aprobaciones aplicadas; D5
respuesta y aprobación son actos distintos con registros distintos; D6 la
atribución es la cuenta del sistema operativo, no autenticación de aplicación;
D7 ningún código cierra issues y #72 sigue abierta.

## 6. Evidencia de exploración

En `feat/a38-human-checkpoints-audit` sobre `origin/develop` `a711ff5`:

- `gh issue view 72`, `33`, `46`, `79` y `80`: unidades de A38 y límites.
- Lectura de `cmd/pandorx/{job_answer.go,job_cmd.go,job_stdio.go,job_children.go,review_approval_cmd.go,worker_cmd.go,setup_flow.go,status_watch.go}`,
  `internal/project/{domain,app/delegate_jobs,adapters/sqlite}`,
  `internal/orchestration/{app/run_flow,app/delegate,adapters/tui,adapters/cli}`,
  `internal/pdd/{domain,app/refinement,adapters/sqlite}` y
  `internal/shared/platform/sqlite`.
- `go test ./internal/project/adapters/sqlite -run 'Resume|Pause|Child|Transition' -count=1`,
  `go test ./cmd/pandorx -run 'JobAnswer|JobStdio|JobChildren|StatusWatch|FollowJobCheckpoints|JobCancel' -count=1`,
  `go test ./internal/pdd/... -count=1` y
  `go test ./internal/orchestration/adapters/tui -run 'Chat|Planner|Pending|Requirement|Recovered' -count=1`:
  en verde.
