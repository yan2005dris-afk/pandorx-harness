# Plan: [A43] Recursos y presupuestos: presupuesto por ejecución y enforcement unificado

Slug: resources-budgets-a43
Status: proposed
Fecha: 2026-12-19
Epic: [#77](https://github.com/yan2005dris-afk/pandorx-harness/issues/77)
Base: `origin/develop` `1660122` · Worktree: `.pandorx/worktrees/a43-resources-budgets-audit` (`feat/a43-resources-budgets-audit`)
Auditoría: `docs/architecture/resources-budgets-a43.md`
ADR: `docs/decisions/0046-execution-budgets.md`
Ticket: `pdd/tasks/resources-budgets-a43.md`

## 1. Descripción y alcance

A43.1 queda entregada por la auditoría de este PR: clasifica cada presupuesto existente, contrasta medido/estimado/desconocido y su alcance, y decide sobre los gates post-hoc que el ADR 0034 §5 asigna a A43.1. A43.2 ya está satisfecha por A11 (#37 cerrada), la admisión previa al claim (ADR 0038) y los límites compartidos del claim (política de scheduling): no se crea issue nuevo. Esta unidad planifica lo que falta: un presupuesto de ejecución durable por Job/ExecutionRun (tokens, coste, turnos), un ledger único por ejecución y un gate antes de invocar en todas las rutas, con agotamiento tipado y reporte aditivo. El ADR 0046 fija el contrato.

Alcance: documentar y decidir; mapear cada criterio de la épica a evidencia o WU; proponer A43.3-A43.5 con alcance y tamaño; contrastar con A42, A36, A37, A39, A40, ADR 0036/0037/0038 para no duplicar. Fuera de alcance: implementar las WUs; re-decidir timeout, concurrencia, ventana de contexto, compactación o autorización; presupuestos de chat interactivo; crear issues individuales; cerrar #77 ni issues relacionados.

Tamaño estimado: L (~1,250-1,650 líneas con pruebas para las WUs; esta entrega documental es S, ~400-420 líneas).
Estrategia de entrega: Stacked PRs por Work Unit (WU1..WU3), cada una ≤600 líneas contra su base inmediata; esta entrega documental es un solo commit medido.

## 2. Dependencias previas

Verificado en `origin/develop` `1660122`:

| Capacidad | Dónde existe hoy |
|---|---|
| Medición por step | `internal/orchestration/domain/receipt.go:87-121`; `internal/orchestration/app/run_flow/step_record.go:17-56` |
| Agregado de uso por Job e intento | `internal/project/app/delegate_jobs/stats.go:127-141,299-361`; `internal/project/adapters/sqlite/delegate_job_stats_repository_sqlite.go:57-92` |
| Gate de tokens/coste | `internal/orchestration/app/gates/token_budget_gate.go:23-59`; `internal/orchestration/app/run_flow/service.go:950-954,1168-1175` |
| Timeout por intento | `internal/project/domain/delegate_job.go:213-226`; `cmd/pandorx/worker_cmd.go:299-308,430-437,513-546`; ADR 0037 |
| Resource limits del worker | `internal/orchestration/app/workerpool/pipeline.go:124-155,193-211`; `cmd/pandorx/worker_admission.go:17-92`; `internal/project/domain/scheduling_policy.go:7-20`; ADR 0038 |
| ExecutionRun autorizado | `internal/project/domain/execution_run.go:90-104`; `internal/shared/platform/sqlite/schema_workspace.go:408-441`; ADR 0040 |
| Ventana y paquete de contexto | `internal/orchestration/app/run_flow/context_package.go:55-118,305-340,500-560`; ADR 0034/0045 |
| Auditoría y contrato A43 | `docs/architecture/resources-budgets-a43.md`; `docs/decisions/0046-execution-budgets.md` |

A43.1 y A43.2 están resueltas como se describe en §1. A42 posee el presupuesto de contexto; A36 el ExecutionRun que esta épica propone dotar de presupuesto; ADR 0036 dejó la medición hecha y el enforcement a esta unidad (`docs/decisions/0036-per-attempt-observability.md:71-81`). Se cita la frontera, no se implementa. Se requiere aprobación humana del plan antes de implementar cualquier WU.

## 3. Specs numeradas

- **S1 - Límite declarado.** Un presupuesto de ejecución se declara por ejecución con tokens, coste y turnos independientes; se valida, 0 desactiva y entra en el fingerprint canónico.
- **S2 - Dueño único.** El presupuesto de ejecución pertenece al Job/ExecutionRun; el de contexto a A42. Un presupuesto no se enforza dos veces ni se reutiliza fuera de su dueño.
- **S3 - Medición por step.** Cada step registra el conteo propio persistido y el del proveedor con sus flags; el ledger agrega cada step una vez y distingue medido, estimado y desconocido.
- **S4 - Enforcement previo.** Antes de cada llamada al proveedor se comprueba el remanente en toda ruta; nunca se comprueba solo después de gastar. Desconocido no se presenta como cero.
- **S5 - Agotamiento tipado.** Superar un límite produce `ErrExecutionBudgetExceeded`, `result_code` propio, evento con causa y estado terminal escalado con el trabajo preservado; nunca `done` ni silencio.
- **S6 - Reintento sin reset.** Un reintento consume el remanente del mismo ledger y no vuelve a contar lo gastado; un hijo hereda el remanente más restrictivo.
- **S7 - Recursos de worker.** Los límites locales (slots, memoria) no se presentan como globales; los compartidos viven en el claim SQL. A43.2 no se re-implementa.
- **S8 - Reporte honesto.** `status`, `lineage show`, `job stats` y el recibo muestran presupuesto, consumido y restante con medido/estimado/desconocido; los campos antiguos se conservan.
- **S9 - Compatibilidad y gobernanza.** Los esquemas son aditivos; sin MCP nuevo; ningún código cierra issues. Entrega documental sin código de producción, push, PR ni cierre.

## 4. Contrato de entrada

Épica #77 leída completa; auditoría A42 (ADR 0034/0045) y auditoría A36 (ADR 0040); ADR 0036/0037/0038 como frontera; issue #37 cerrada. Base `origin/develop` `1660122` en el worktree `a43-resources-budgets-audit`. Se inspeccionan código y tests existentes; no se requiere credencial, proveedor ni servicio externo. No se abren bases del usuario.

## 5. Contrato de salida

Este PR entrega la auditoría con citas archivo:línea, el ADR 0046, el ticket `pdd/tasks/resources-budgets-a43.md` y este plan. Las WUs futuras entregan el presupuesto durable, el ledger y gate en todas las rutas, y el agotamiento tipado con reporte. No se promete presupuesto de chat ni reserva exacta de memoria, y no se cierra la épica.

## 6. Seguridad y resiliencia

Esta unidad es documental y de solo lectura: no ejecuta proveedores, workers, bases del usuario ni tests destructivos. Las WUs futuras tocan `run_flow`, `workerpool`, `delegate`, `project/domain` y adaptadores SQLite, y se prueban con proveedores falsos y bases efímeras en `t.TempDir()`.

- **Destructive Testing Plan:** solo lectura en esta unidad. Las WUs usarán binarios y proveedores falsos, bases SQLite efímeras en `t.TempDir()` y fixtures sin secretos; nunca la base, los Jobs, los worktrees ni los procesos reales del usuario. Probar: un límite agotado no invoca al proveedor en ninguna ruta; un reintento no reinicia el consumo; un step legacy desconocido no se lee como cero; un proveedor que reporta de menos no cambia la decisión; un recibo viejo conserva su hash; un hijo no excede el remanente del padre. Cada recurso se limpia incluso al fallar.
- La autorización no cambia: un presupuesto no autoriza nada (A40, ADR 0040). La cancelación humana precede al agotamiento de presupuesto.
- Sin secretos nuevos: el ledger guarda conteos, ids y flags, nunca prompts ni salidas.
- Sin MCP nuevo y sin cierre automático de issues.

## 7. Archivos afectados

Este PR documental:

- `docs/architecture/resources-budgets-a43.md`
- `docs/decisions/0046-execution-budgets.md`
- `pdd/tasks/resources-budgets-a43.md`
- `pdd/progress/resources-budgets-a43.md`

WUs futuras: `internal/orchestration/domain/` (`receipt.go`, `lineage.go`, `flow.go`, `frozen_config.go` y un tipo de presupuesto/uso), `internal/orchestration/app/run_flow/` (`service.go`, `run_delegated.go`, `initial_design.go`, `step_record.go`, `types.go`), `internal/orchestration/app/gates/`, `internal/project/domain/` (`delegate_job.go`, `execution_run.go`), `internal/project/adapters/sqlite/` (Job y stats), `internal/project/app/delegate_jobs/`, `internal/orchestration/app/delegate/`, `cmd/pandorx/` (`worker_cmd.go`, `delegate_cmd.go`, `job_stats.go`, `status_cmd.go`), `internal/shared/platform/sqlite/engine.go`, `internal/orchestration/adapters/cli/cli_lineage.go` y pruebas/fixtures.

## 8. Unidades propuestas

### WU1 - Presupuesto durable declarado por ejecución
- **Base:** `develop`. **Alcance:** S1, S2, S9.
- **Diseño:** tipo `ExecutionBudget` con `MaxTokens`, `MaxCostUSD`, `MaxTurns`, validación no negativa y 0 = desactivado, y su codificación canónica para fingerprint. Se declara en la petición de delegación y, opcionalmente, en el ticket; el más restrictivo gana. Se persiste en columnas nuevas de `delegation_jobs` (mismo patrón que `budget_lines`/`execution_timeout_ms`, migración aditiva) y en `FrozenConfig` con versión de hash nueva; el fingerprint de petición sube de versión. El hijo hereda el remanente más restrictivo; el reintento no recibe copia nueva. `pandorx run` conserva `max_tokens`/`max_cost_usd` del flow y añade `max_turns`. No se enforza todavía.
- **Pruebas:** validación de negativos y cero; roundtrip por repositorio y por JSON; filas legacy leen 0; dos peticiones que difieren solo en presupuesto no se deduplican; hijo ≤ padre; `FrozenConfig` cambia de hash; ningún proveedor se invoca.
- **Archivos y estimación:** `orchestration/domain/{frozen_config.go,flow.go}` + tipo nuevo, `project/domain/delegate_job.go`, `project/adapters/sqlite/delegate_job_repository_sqlite.go`, `shared/platform/sqlite/engine.go`, `orchestration/app/delegate/{service.go,types.go}`, `cmd/pandorx/{delegate_cmd.go,cli_run.go}`, pruebas; 500-600 líneas.

### WU2 - Ledger único y gate antes de invocar en todas las rutas
- **Base:** WU1. **Alcance:** S3, S4, S6, S7.
- **Diseño:** un ledger por ejecución construido de los steps sellados de todos los lineages del Job (misma proyección de `job stats`), con medido/estimado/desconocido. El step registra la estimación propia del contador heurístico (id/versión) en campos aditivos y su preimagen de sello solo los incluye cuando existen, para preservar identidades legacy. El gate corre antes de cada llamada en `Run`, `RunDelegated`, diseño inicial, reanudación de plan y correcciones; compara el remanente con la estimación propia, registra los conteos del proveedor y marca `unverified` si hay steps legacy. Los turnos cuentan steps sellados. El ledger se siembra del remanente del Job en cada intento; nunca se reinicia ni se re-cuenta.
- **Pruebas:** el proveedor no se invoca con el límite agotado en cada ruta; un loop de corrección sin líneas nuevas se corta por turnos; un reintento usa el remanente y no duplica lo gastado; un step legacy desconocido no vale cero; un proveedor que reporta menos no cambia la decisión; el ledger del Job coincide con `job stats`.
- **Archivos y estimación:** `run_flow/{service.go,run_delegated.go,initial_design.go,step_record.go,types.go}`, `orchestration/domain/{receipt.go,lineage.go}` + tipo de uso, `gates/`, `project/app/delegate_jobs/stats.go`, `cmd/pandorx/worker_cmd.go`, pruebas; 550-600 líneas.

### WU3 - Agotamiento tipado y reporte aditivo
- **Base:** WU2. **Alcance:** S5, S8, S9.
- **Diseño:** `ErrExecutionBudgetExceeded{Limit, Used, Max}` en el dominio; en cualquier ruta produce `result_code` `execution_budget_exceeded`, causa de evento propia y estado terminal `escalated` con el trabajo preservado, sin reintento. Se unifica la semántica de los dos bucles (hoy uno invalida y otro escala). `status` y `lineage show` muestran presupuesto/consumido/restante; `job stats` añade presupuesto y restante a su uso medido; el recibo gana un agregado opcional con medido/estimado/desconocido sin tocar los campos de orchestrator, preservando el hash de recibos viejos.
- **Pruebas:** la misma causa termina igual en ambos bucles; el worker registra el `result_code`; no hay reintento sin presupuesto; `status` muestra restante; un recibo viejo valida con su hash; el nuevo recibo agrega una vez y renderiza desconocido como desconocido.
- **Archivos y estimación:** `orchestration/domain/{receipt.go,lineage.go}`, `gates/`, `run_flow/{service.go,run_delegated.go}`, `project/app/delegate_jobs/{service.go,stats.go}`, `cmd/pandorx/{worker_cmd.go,status_cmd.go,job_stats.go}`, `orchestration/adapters/cli/cli_lineage.go`, `orchestration/adapters/delegation/task_status.go`, pruebas; 350-500 líneas.

## 9. Orden, dependencias y entrega

WU1 -> WU2 -> WU3, en Stacked PRs. Cada WU se mide contra su base inmediata con `pdd pr-size` y no supera 600 líneas. Total estimado: 1,250-1,650 líneas con pruebas. Esta entrega documental es un solo commit, sin push, PR ni cierre.

## 10. Riesgos

- **R1 - Bloquear en desconocido.** El contador propio siempre estima y lo desconocido se marca `unverified`; nunca se asume cero.
- **R2 - Doble conteo.** Un ledger por ejecución; la atribución por intento es solo reporte y `job stats` es la referencia de igualdad.
- **R3 - Reset en reintento.** El presupuesto vive en el Job/ExecutionRun; un reintento lee el remanente y no reinicia.
- **R4 - Semántica terminal divergente.** WU3 fija un solo resultado y lo prueba en ambos bucles antes de tocar el reporte.
- **R5 - Número de ADR ocupado.** 0046 está libre; si otra rama lo toma, se renumera.

## 11. Decisiones propuestas para aprobación humana

- **D1:** Aprobar el ADR 0046 como contrato de presupuestos de ejecución, sin reemplazar ADR 0034/0036/0037/0038/0045.
- **D2:** Aceptar A43.1 como entregada y A43.2 como ya satisfecha por A11/ADR 0038, sin issue nuevo.
- **D3:** Implementar WU1 antes de enforzar (WU2) y WU3 después, para que el reporte no preceda al ledger.
- **D4:** Usar el contador propio para el enforcement y registrar el del proveedor; si el remanente es desconocido, no bloquear solo por desconocimiento.
- **D5:** No cerrar #77 ni issues relacionados automáticamente.

## 12. Estado final y verificación (este PR)

| Check | Requerido | Comando | Estado |
|---|---|---:|---|
| Validación del plan | Sí | `go run ./cmd/pandorx pdd validate plan pdd/progress/resources-budgets-a43.md` | passed |
| Whitespace y alcance del worktree | Sí | `git diff --cached --check`; `git status --short --branch` | 4 archivos previstos |
| Tamaño del commit | Sí | `go run ./cmd/pandorx pdd pr-size --base origin/develop --head HEAD` | passed |

## 13. Mapa criterio de aceptación de la épica -> prueba

| Criterio | Prueba / evidencia | WU |
|---|---|---|
| A43.1: tabla separa medidos, estimados y desconocidos por proceso/proyecto | §1-§3 de la auditoría | Entregada |
| A43.2: un límite no reclama sin capacidad y no se presenta como global | `pipeline.go:124-155`; `pipeline_test.go:60-110`; `scheduling_policy.go` | Ya entregada (A11) |
| S5: la misma causa termina igual (escalada, nunca `done`) en todas las rutas | `TestRunStopsByTurnsBeforeTheNextStep`; `TestInitialDesignStopsBeforeTheOrchestrator`; `TestPlanResumeStopsBeforeThePlanner`; `TestCorrectionStopsByTurns`; `TestDelegatedRetryEnforcesTheSeededLedger`; `TestExecuteJobBudgetExhaustionIsTerminalWithoutRetry` | WU3 |
| S5: el worker registra `result_code` y no reintenta sin presupuesto | `TestExecuteJobBudgetExhaustionIsTerminalWithoutRetry` (Job fallido, `execution_budget_exceeded`, `retry_count=0`, linaje escalado) | WU3 |
| S8: `status`/`job stats`/recibo muestran presupuesto, consumido y restante con medido/estimado/desconocido | `TestTaskStatusLineageReportsExecutionBudget`; `TestJobUsageMatchesTheExecutionLedger`; `TestLineageReceiptAggregatesExecutionOnce` | WU3 |
| S8/S9: el recibo viejo conserva su hash y los campos de orchestrator no cambian | `TestReceiptWithoutExecutionKeepsItsHash`; `TestLineageReceiptAggregatesExecutionOnce` | WU3 |
| S6: el hijo hereda el remanente del padre y un padre agotado no despacha | `TestRemainingChildBudgetNeverExceedsTheParent`; `TestInheritChildRequestNeverGivesMoreThanTheParent` | WU3 |
| Épica: decisiones aplicables con ADR y alternativas | ADR 0046; §3 y §6 de la auditoría | Documental |
| Épica: unidades resueltas o descartadas justificadamente | §6 de la auditoría; §8 de este plan | Documental |
| Épica: compatibilidad y gobernanza, sin cierre automático | §6 de este plan; D5 | Documental |
