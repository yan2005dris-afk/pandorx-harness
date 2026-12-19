# Auditoría A43: recursos y presupuestos de ejecución

- **Fecha:** 2026-12-19
- **Base:** `origin/develop` `1660122` (A42 WU5 integrada).
- **Épica:** [#77](https://github.com/yan2005dris-afk/pandorx-harness/issues/77) (A43, M2).
- **Autoridad previa:** ADR 0034 §5/§9 (A43.1 posee los gates post-hoc y los recursos no-prompt), ADR 0036 §7 (medición separada del enforcement), ADR 0037 (tiempo por intento), ADR 0038 (pipeline del worker), ADR 0040 (ExecutionRun), ADR 0045 (ventana e historial).
- **Alcance:** presupuestos de ejecución (tokens, coste, tiempo, turnos), recursos de worker y superficies de reporte. El presupuesto de contexto (bloques, inyección, ventana del modelo) es de A42 y no se re-audita.
- **Límites:** solo lectura de código y tests en `1660122`; no se ejecutaron proveedores, workers ni tests; no se abrieron bases del usuario; los conteos citados son declaraciones de código, no tokens medidos.

## 1. Qué existe hoy

| Recurso | Declarado | Consumido | Enforzado | Reportado | Alcance |
|---|---|---|---|---|---|
| Contexto del prompt (bloques, inyección, ventana) | `budget_plan` (A42) | contador heurístico por bloque | Sí, al ensamblar (A42) | Manifiesto del paquete | Por llamada |
| Tokens in/out de un step | No | `StepRecord.TokensIn/Out` + flags | Solo gate post-hoc si el flow declara | `StepRecord`, `telemetry`, `job stats`, OTLP | Por step |
| Coste de un step | No | `StepRecord.CostUSD` + flag | Solo gate post-hoc si el flow declara | Igual que tokens | Por step |
| Tokens/coste del flow | `FlowSpec.MaxTokens/MaxCostUSD` | suma de steps medidos | Antes de cada step del bucle principal; no en todas las rutas | Error tipado; telemetría | Por lineage |
| Tiempo por intento | `execution_timeout_ms` | `started_at` → transición terminal | Deadline de contexto + terminación del árbol | `status` (ms/deadline), evento de timeout | Por intento |
| Turnos / llamadas | No | steps sellados | No | Conteo de steps | Por lineage |
| Correcciones | `budget_lines` | `CorrectionChangedLines` | Sí, antes de otra corrección | Lineage y recibo | Por lineage |
| Slots de worker | `--concurrency` | jobs admitidos | Admisión local antes del claim | Solo stderr | Por proceso |
| Memoria libre | `PANDORX_WORKER_MIN_FREE_MB` | `MemAvailable` | Umbral local antes del claim | Aviso cada 30s | Por proceso |
| Límites global/provider/modelo | `SchedulingPolicy` | jobs con lease | En el claim SQL | `job stats`/eventos | Por base (proyecto) |
| Cola | `--max-queued` | jobs encolados | Al encolar | Error de admisión | Por cliente |
| Lease | `--lease` | heartbeat | Renovación y expiración | `status` heartbeat | Por intento |
| Reintentos | `max_attempts` | `retry_count` | Política de recuperación | `job stats` | Por Job |
| ExecutionRun | Nada | Nada | Nada | `status` (referencias) | Por ejecución |

## 2. Inventario con evidencia

### 2.1 Medición por step

- `StepRecord` sella `TokensIn`, `TokensOut`, `CostUSD`, los flags `TokensInMeasured`, `TokensOutMeasured`, `CostMeasured`, `DurationMs` y la identidad (`internal/orchestration/domain/receipt.go:87-121`). `BuildStepRecord` los copia de la respuesta del proveedor (`internal/orchestration/app/run_flow/step_record.go:17-56`).
- Las flags las fija cada adaptador y no significan lo mismo: `claude` y `codex` marcan lo que reportan (`internal/orchestration/adapters/providers/claude/claude.go:208-215`; `providers/codex/codex.go:202-210`), `gemini` y `ollama` dejan flags nulas (`providers/gemini/gemini.go:146-158`; `providers/ollama/ollama.go:313-317`), y `junie` devuelve cero con la flag en falso cuando no hay uso estructurado (`providers/junie/junie.go:286-291,350-356`).
- El gate trata una flag nula con valor > 0 como medido, y una flag explícita manda aunque el valor sea > 0 (`internal/orchestration/app/gates/token_budget_gate.go:34-47,61-73`). Un proveedor que reporta pero marca `false` queda fuera del cómputo.
- Una llamada fallida no produce `StepRecord`: el worker documenta que el esquema de intento no contabiliza tokens ni coste y que solo un resultado tardío del proveedor puede probar uso (`cmd/pandorx/worker_cmd.go:941-957`; `internal/shared/platform/sqlite/schema_workspace.go:195-213`).

### 2.2 Presupuesto de tokens/coste y gate

- El límite se declara en el flow: `max_tokens`, `max_cost_usd` (`internal/orchestration/domain/flow.go:64-65`), validado no negativo (`:98-103`) y congelado en el pin de plantilla (`:397-398,432-433`). Ningún YAML de `examples/` o del producto lo declara hoy: solo aparece en docs y tests.
- El gate suma solo steps medidos y falla con `>` estricto (`internal/orchestration/app/gates/token_budget_gate.go:23-59`); devuelve `TokenBudgetExceededError` (`:11-21`).
- Se aplica antes de cada step del bucle principal (`internal/orchestration/app/run_flow/service.go:950-954`) y antes de cada corrección (`:1168-1175`), con prueba que fija que el implementer no corre tras excederse (`context_budget_test.go:44-60`).
- No se aplica en el diseño inicial (`initial_design.go:127`), en la reanudación de una decisión de plan (`service.go:905`), en el loop de `RunDelegated` (`run_delegated.go:535-648`), ni en el chat (`internal/chat/app/send_message/service.go:411-441` solo reporta coste).
- El flow sintetizado de una delegación no lleva presupuesto (`run_delegated.go:935-960`): el gate está desactivado en la ruta principal del worker.
- La misma condición termina distinto: en `:952` va a `failClosed` e invalida (`service.go:1286-1305`); en `:1169` escala y preserva. No hay `result_code` mapeado (solo el budget de diff lo tiene: `internal/orchestration/app/delegate/service.go:47-57`).

### 2.3 Tiempo, turnos y reintentos

- El tiempo es un presupuesto por intento: `execution_timeout_ms` durable en el Job (`internal/project/domain/delegate_job.go:58-62`), default 60m y máximo 7 días (`:213-226`), ADR 0037 §1 (`docs/decisions/0037-job-execution-timeout.md:50-65`).
- El worker deriva el deadline desde el claim, cancela con causa tipada, termina el proceso y persiste el resultado bajo lease (`cmd/pandorx/worker_cmd.go:299-308,430-437,513-546`); `status` expone ms y deadline (`internal/orchestration/adapters/delegation/task_status.go:81-85,192`). Es un límite duro para el intento, no para el Job.
- Los reintentos se acotan por `max_attempts` (4 por defecto) (`internal/project/domain/delegate_recovery_policy.go:6-9`; `delegate_job.go:43-45`), no por un presupuesto de turnos.
- No hay tope de turnos: el loop de corrección puede repetir mientras las líneas cambiadas no lleguen al budget (`service.go:1161-1251`; `run_delegated.go:615-648`); solo lo cortan el budget de líneas o el deadline del intento.

### 2.4 Recursos de worker

- Concurrencia: `--concurrency` (auto = 5 o `PANDORX_WORKER_CONCURRENCY`) (`internal/orchestration/app/delegate/worker_concurrency.go:10,22-56`), acotada por el límite global compartido (`cmd/pandorx/worker_cmd.go:130-183`).
- El pipeline reserva admisión antes de reclamar: un slot ocupado bloquea el siguiente claim (`internal/orchestration/app/workerpool/pipeline.go:124-155,193-211`; prueba en `pipeline_test.go:60-110`). Esto cumple el criterio de A43.2.
- Memoria: umbral de `MemAvailable` por proceso (`cmd/pandorx/worker_admission.go:17-92`), no una reserva por Job.
- Límites compartidos: global, por proveedor y por modelo en el claim SQL (`internal/project/domain/scheduling_policy.go:7-20`; `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:413,523`), con envejecimiento de prioridad. `--max-queued` acota la cola por cliente (`internal/orchestration/adapters/cli/delegation_composition.go:46-47,172`).
- ADR 0038 decide el orden y el ciclo de vida (`docs/decisions/0038-worker-concurrency-pipeline.md:29-55`); no hay coordinador entre procesos.

### 2.5 Ventana y contexto (A42, no se duplica)

- La ventana del modelo y el `budget_plan` son de A42: `ContextWindow`, `BudgetEntry`, `ReportedUsage` y el descarte declarado viven en `internal/orchestration/app/run_flow/context_package.go:55-118,305-340,500-560`; ADR 0034 §5 y ADR 0045 D5.
- Los conteos del proveedor se registran después de la llamada y nunca se enforzan (`context_package.go:89-92,1980`). A43 no los re-enforza.

### 2.6 Reporte

- `lineage show` imprime id, flow, tarea, estado, steps, lentes, correcciones y líneas; no tokens ni coste (`internal/orchestration/adapters/cli/cli_lineage.go:84-97`). `--format otlp` sí exporta `pandorx.tokens_in/out` y `pandorx.cost_usd` por step (`internal/orchestration/app/telemetry/otlp.go:95-97`).
- `pandorx telemetry [lineage-id]` agrega por proveedor, rol y lente, distinguiendo medido de desconocido (`cmd/pandorx/telemetry_cmd.go:22-120`; `internal/orchestration/app/telemetry/service.go:54-171`).
- `pandorx job stats` proyecta uso por Job y por intento desde los steps sellados de todos los lineages del Job, con `unknown`/ambiguo (`internal/project/app/delegate_jobs/stats.go:127-141,220-245,299-361`; `cmd/pandorx/job_stats.go:17-111`). Es la vista de consumo más completa.
- El recibo solo agrega tokens/coste del orchestrator (`internal/orchestration/domain/lineage.go:736-748,674-722`; `receipt.go:253-281`). `DelegatedRunResult` suma todos los steps sin filtrar por flag (`run_delegated.go:758-766,783-795`).
- `status` muestra estado, fase, heartbeat, timeout y review, no consumo (`internal/orchestration/adapters/delegation/task_status.go:53-96`).

### 2.7 ExecutionRun (A36)

- `ExecutionRun` fija tarea congelada, autorización, referencias y estado; no tiene presupuesto (`internal/project/domain/execution_run.go:90-104`). La fila reserva `payload` para datos aditivos sin DDL (`internal/shared/platform/sqlite/schema_workspace.go:408-441`; `internal/project/adapters/sqlite/execution_run_repository_sqlite.go:28-35`).
- `FrozenConfig` sella rol, proveedor, modelo, skills, capacidades, `budget_lines` y `execution_timeout_ms` en el hash de configuración (`internal/orchestration/domain/frozen_config.go:14-47`), no tokens/coste/turnos.

## 3. Clasificación (mandato de ADR 0034 §9)

| Presupuesto | Clase | Decisión propuesta |
|---|---|---|
| Ventana del modelo | duro, por llamada | A42 (no se toca) |
| Inyección de bloques | duro, por paquete | A42 (no se toca) |
| Tokens/coste del flow | registrado hoy | Debe ser **duro** si se declara (ADR 0046) |
| Tokens/coste/turnos por ejecución | inexistente | **Duro** si se declara (ADR 0046) |
| Líneas de corrección | duro | Se conserva (`budget_lines`) |
| Diff del PR | duro | Se conserva (`MaxPRDiffLines`) |
| Tiempo por intento | duro | Se conserva (ADR 0037) |
| Tokens/coste del proveedor | registrado | Se registra para conciliar; no enforza |
| Slots, memoria, límites globales | duro local / duro proyecto | Se conserva (ADR 0038, scheduling) |
| Lease y TTL de cola | externo | No se re-decide |

- **Medido, estimado y desconocido:** medido es lo que el adaptador reporta con flag; estimado es el contador propio (`contextmgmt.HeuristicCounter`, `internal/context_mgmt/domain/token_counter.go:7-27`); desconocido es lo que no se reportó y nunca se muestra como cero.
- **Doble enforcement:** el ensamblador de contexto y el gate post-hoc son disjuntos (prompt vs consumo); el gate de tokens y el timeout son disjuntos (uso vs tiempo). No hay presupuesto aplicado dos veces.
- **Bypass:** hoy existe en las rutas de §2.2; es la brecha principal.

## 4. Brechas

| ID | Brecha | Evidencia | Impacto |
|---|---|---|---|
| G1 | Gate ausente en diseño inicial, reanudación de plan, `RunDelegated` y chat | `service.go:905,950-954`; `initial_design.go:127`; `run_delegated.go:535-648` | La ruta del worker no se detiene por consumo |
| G2 | Sin presupuesto declarado en la ruta real | `run_delegated.go:935-960`; `flow.go:64-65`; `cli_run.go:217-228` | El gate nace desactivado |
| G3 | Enforcement post-hoc y solo si el proveedor midió | `token_budget_gate.go:34-50`; `worker_cmd.go:941-957` | No acota el gasto: se comprueba después de gastar y no ve fallos |
| G4 | Semántica terminal inconsistente y sin `result_code` | `service.go:950-954,1168-1175,1286-1305`; `delegate/service.go:47-57` | Misma causa, estado durable distinto; el worker ve un fallo genérico |
| G5 | Agregados de uso distintos entre telemetría, gate, stats y recibo | `stats.go:157-191,299-361`; `lineage.go:736-748`; `run_delegated.go:758-766` | Totales que no cuadran entre superficies |
| G6 | Turnos sin límite | `service.go:1161-1251`; `run_delegated.go:615-648` | Llamadas repetidas dentro del timeout |
| G7 | Sin presupuesto durable por ejecución | `execution_run.go:90-104`; `frozen_config.go:14-47`; `delegate_job.go:54-62` | Un reintento no conoce el remanente |
| G8 | Reporte fragmentado | `task_status.go:53-96`; `cli_lineage.go:84-97`; `job_stats.go:57-111` | El operador no ve presupuesto/restante donde mira |

## 5. Contraste con otras épicas

| Épica | Qué posee | Qué A43 consume | No se re-audita |
|---|---|---|---|
| A42 (#76) | Paquete de contexto, `budget_plan`, ventana (ADR 0034/0045) | `totals` y `budget_plan` como inventario del prompt | Composición y ventana |
| A36 (#70) | ExecutionRun autorizado (ADR 0040) | La ejecución durable como dueña del presupuesto | Estados y autorización |
| A37 (#73) | Conversación con identidad (ADR 0041) | Nada: A43 no toca historial |
| A39 (#71) | Plantillas versionadas y pin (ADR 0043) | El presupuesto viaja en el flow pineado | Carga y validación |
| A40 | Autorización (ADR 0032/0040) | Nada: un presupuesto no autoriza |
| JOB-08/09/12 | Reintentos, cancelación, observabilidad por intento (ADR 0036/0037) | El ledger por Job y el reporte | Políticas de retry y timeout |
| WORKER-CONCURRENCY | Pipeline y orden (ADR 0038) | Slots, admisión y límites compartidos | Orden, writer y lifecycle |

## 6. Disposición de las unidades candidatas

- **A43.1 - Entregada por esta auditoría.** Cumple el mandato de ADR 0034 §9: clasifica presupuestos, decide sobre los gates post-hoc, cubre recursos de worker y verifica doble enforcement y bypass. Queda enlazada a `docs/architecture/resources-budgets-a43.md`.
- **A43.2 - Ya entregada; no crear issue.** El límite local se aplica antes del claim (`pipeline.go:124-155`) y no se presenta como global: el límite global vive en el claim SQL (`scheduling_policy.go`; `delegate_job_repository_sqlite.go:413,523`), con evidencia en `pipeline_test.go:60-110` y `worker_admission_test.go`. A11 (#37) está cerrada. Lo que falta (mostrar capacidad en `status`, reserva de memoria por Job) es cosmético o heurístico, no un límite nuevo.
- **A43.3 - Necesaria (WU1):** presupuesto durable declarado por ejecución, con validación, fingerprint, herencia restrictiva y sin reset en reintentos.
- **A43.4 - Necesaria (WU2):** un ledger por ejecución y gate antes de invocar en todas las rutas, con turnos y contador propio.
- **A43.5 - Necesaria (WU3):** agotamiento tipado y durable, más reporte aditivo en `status`, `lineage show`, `job stats` y recibo.
- **Descartadas:** re-decidir timeout (ADR 0037) o concurrencia (ADR 0038); ventana o compactación (A42); presupuestos de chat interactivo sin ExecutionRun (no hay estado terminal que fallar); reserva exacta de memoria por Job (sin evidencia de que el umbral actual sea insuficiente); matriz de cuotas por proveedor (dato externo, no del harness).

## 7. Riesgos y límites

- **R1 - Bloquear en desconocido.** Un presupuesto que trata lo no medido como cero detendría trabajo sano; el ADR exige contador propio y `unverified` explícito.
- **R2 - Doble conteo.** Un ledger por ejecución, atribuido por step una vez; la vista por intento es solo reporte.
- **R3 - Reset silencioso en reintento.** El presupuesto pertenece al Job/ExecutionRun, no al intento; un reintento consume el remanente y no recuenta lo gastado.
- **R4 - Citas de tests como resultados.** No se ejecutaron; se citan como fuente, no como evidencia observada.
