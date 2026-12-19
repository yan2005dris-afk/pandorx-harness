# Artefactos y referencias (A44): auditoría y unidades restantes

- **Estado:** Propuesta de auditoría (sin código de producción; el contrato se propone en [ADR 0047](../decisions/0047-artifact-identity-and-references.md))
- **Fecha:** 2026-12-19
- **Base observada:** `origin/develop` en `be83e74` (worktree `a44-artifacts-audit`, rama `feat/a44-artifacts-audit`)
- **Épica:** [#78 - A44 Artefactos y referencias](https://github.com/yan2005dris-afk/pandorx-harness/issues/78)
- **Entradas:** [A42](context-packages-a42.md), [A43](resources-budgets-a43.md), A46 ([#80](https://github.com/yan2005dris-afk/pandorx-harness/issues/80)), U08 ([#64](https://github.com/yan2005dris-afk/pandorx-harness/issues/64)), ADR 0016, 0030, 0033, 0034 y 0045
- **Plan y evidencia:** [`pdd/progress/artifacts-references-a44.md`](../../pdd/progress/artifacts-references-a44.md)

## Resumen

A44.1 queda entregada por esta auditoría: inventaría qué artefactos producen las ejecuciones, cómo se referencian, dónde viven y qué los borra. A44.2 es necesaria, pero su criterio mezcla dos contratos (identidad/referencia y persistencia/lectura verificada) y se propone partirla en A44.3-A44.7; A44.8 (Studio U08b) queda condicionada al destino de Studio y a A46.1.

Lo que existe: salidas completas por step con hash, referencias textuales ejecutables (`previous_output`), un árbol PDD de documentos vivos con revisión y espejo SQLite, parches de worktree en disco, y poda explícita de Jobs y spans. Lo que falta: un tipo de referencia durable con origen validado, un almacén inmutable direccionado por contenido, persistencia del manifiesto de contexto y `PromptHash` veraz, contenido grande fuera del payload, y retención para los stores de artefactos. Ningún código de producción cambia en esta entrega.

## 1. Qué existe hoy

| Artefacto | Creado por | Referenciado como | Recuperado con | Expira / se limpia |
|---|---|---|---|---|
| Salida de step (plan, apply, review, findings) | `run_flow` al sellar | `StepRecord.Output` + `OutputHash`; `PlanRevision{StepID,OutputHash}` | `lineage show --output <step>`; replay de historial | Nada; `trace prune` no lo toca |
| Resultado del Job | worker al terminar | `delegation_jobs.{lineage_id,step_id,output}` | `status` / `task_status` (resumen de 200 bytes) | `job prune` borra la fila; no el lineage |
| Salida materializada | `delegate` | ruta `.pandorx/outputs/<stepID>.md` en el prompt | el agente lee la ruta | Nada |
| Ticket materializado | `delegate` | ruta `.pandorx/tickets/<ticketID>.md` | el agente lee la ruta | Nada |
| Informe de etapa PDD | `report.Save` | ruta `pdd/active/<slug>/<etapa>.md` | `pdd read`; board (sin cablear) | Se sobrescribe; nunca se poda |
| Especificación de tarea | `report.SaveTask` | `pdd/tasks/<slug>.md` | `pdd read`; agentes | No se sobrescribe; nunca se poda |
| Documento vivo | `pdd move` / board | `pdd/<columna>/<slug>.md` + fila `tasks` | `pdd read`, `task show`, import/export | Movimiento explícito a archivo |
| Contexto KDD | `pandorx init` | `pdd/context/...` | agentes | Vista materializada: se reescribe |
| Worktree, rama y parche | `WorktreeManager` | ruta, rama, `.pandorx/worktrees/<job>.patch` | git; lectura del parche | Política de retención + `worktree gc` |
| Lineage, step y recibo | `LineageStoreSQLite` | id, `Identity`, payload | `lineage show/list` | Sin poda; el recibo no se persiste en producción |
| Span | `trace` | trace/span id + hashes | `trace show` | `trace prune` |
| Mensaje de chat | `ChatRepositorySQLite` | session/message id + secuencia | TUI; `ListMessages` | `ClearSession`/`DeleteSession` explícitos |
| Log de Job | worker | `~/.pandorx/jobs/<job>.log` | cola de `status` | Nada |
| Artefacto de Studio (U08) | — | `task_status.Artifacts` (preview de 80 bytes) | JSON / MCP | Solo el mock |

## 2. Inventario con evidencia

### 2.1 Salidas, findings y planes

- La unidad es `StepRecord`: lleva `Output`, `OutputHash`, `PromptHash`, `Findings`, `ReviewWorkspace`, sesión del proveedor y presupuesto estimado (`internal/orchestration/domain/receipt.go:87-131`). `Seal` hashea la salida dentro de la preimagen, pero **no** incluye el campo `OutputHash` ni lo re-verifica (`receipt.go:147-183`); lo fija `BuildStepRecord` (`internal/orchestration/app/run_flow/step_record.go:54`) y lo consume la revisión de plan (`internal/orchestration/domain/lineage.go:251-263`; `run_flow/service.go:1536-1556`).
- Se persiste tres veces: en `lineages.payload` (que serializa todos los `Steps`), en una fila por step de `step_records.payload` y en `delegation_jobs.output` (`internal/orchestration/adapters/sqlite/lineage_store_sqlite.go:37-125`; `internal/shared/platform/sqlite/schema_workspace.go:8-32,139-188`; `cmd/pandorx/worker_cmd.go:921-925`; `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:773-800`). No hay tope de tamaño en ninguna de las tres.
- Los findings se duplican en `StepRecord.Findings`, en `Lineage.LensResults` y en el recibo (`lineage.go:644-673,746-770`); la corrección solo recibe el texto de los no-info, sin evidencia ni `proof_refs` (`run_flow/service.go:2322-2332`).
- Las revisiones de plan guardan `StepID` + `OutputHash` + decisión + resultado del plan review, no el contenido (`lineage.go:233-298`). El checkpoint de revisión es un contador más feedback (`lineage.go:301-333`).

### 2.2 Referencias y recuperación

- `previous_output` es una referencia textual: qué step, qué lineage, dónde está el store y el comando para leerlo (`internal/orchestration/app/run_flow/previous_output.go:18-52`). El probe fija que el sello atestigua la referencia y no el contenido (`run_flow/render_by_reference_probe_test.go:198-235`) y que la corrección recibe la referencia al implementer (`:266-340`).
- La recuperación es `pandorx lineage show <lineage> --output <step> [--db <store>]`, que imprime `StepRecord.Output` sin verificar hash (`internal/orchestration/adapters/cli/cli_lineage.go:39-104`). El probe ejecuta el comando incrustado en el prompt (`cmd/pandorx/lineage_reference_runnable_probe_test.go:134-146`), pero el comando depende de la ruta del store y no de una identidad.
- `previous_diff` no es un diff del workspace: es la salida anterior destilada y truncada a 200 líneas por sección (`run_flow/variables.go:113-130`; `internal/shared/platform/distill/distill.go:49-93`). `reviewer_findings` es texto completo y `plan_output` es el plan completo (`run_flow/service.go:1739,1776-1783,2104-2161`). El registro tipado los declara (`internal/orchestration/domain/template_vars.go:37-52`).
- El manifiesto de contexto se ensambla y valida (`run_flow/context_package.go:55-73,282-301,368-413,502-600`) y se pasa al proveedor (`run_flow/port.go:210-254`), pero ningún adaptador lo lee y nada lo persiste; `ReportedUsage` se muta después de la llamada y se pierde (`context_package.go:613-616`).
- `PromptHash` es el hash de la entrada (tarea o referencia), no del prompt, salvo en plan review, que sí hashea su prompt (`step_record.go:53`; `run_flow/service.go:1732`). El probe fija hoy ese comportamiento (`run_flow/render_by_reference_probe_test.go:198-235`). El ADR 0034 §9 lo registra como requisito de A44 (`docs/decisions/0034-context-package-manifest.md:290`).
- El recibo se imprime pero no se persiste en la ruta de `pandorx run`: `ReceiptSinkSQLite` existe y no se cablea (`internal/orchestration/adapters/sqlite/receipt_sink_sqlite.go:18-26`; `internal/orchestration/adapters/cli/cli_run.go:197-213`).

### 2.3 Dónde se almacena y cuánto ocupa

- Raíces: `~/.pandorx` por defecto, con una base por workspace resuelto (`internal/shared/platform/storage/paths.go:33-43,87-121`); worktrees en `~/.pandorx/worktrees` (`paths.go:125-150`; `run_flow/worktree.go:593-598`); parches y rama en `<repo>/.pandorx/worktrees` (`worktree.go:399-437`); salidas y tickets materializados en `<workspace>/.pandorx/{outputs,tickets}` (`internal/orchestration/adapters/fs/delegate_materializer_fs.go:19-44`); el árbol PDD en el workspace (`internal/orchestration/adapters/artifacts/store.go:90-103`).
- Modos inconsistentes: el store PDD escribe `0644` archivos y `0755` directorios (`store.go:64-67`), mientras materializer y logs escriben `0600/0700` (`delegate_materializer_fs.go:33-40`; `internal/project/app/delegate_jobs/log.go:63-66`).
- Las salidas materializadas y el listado de cambio se escriben bajo `cfg.WorkspaceDir`, que en el worker es el worktree del Job (`cmd/pandorx/worker_cmd.go:726`; `internal/orchestration/app/delegate/service.go:607-617`). En un worktree transitorio el directorio se elimina al terminar (`run_flow/worktree_strategy.go:38-80`): el parche y la rama se conservan, pero la ruta que recibió el revisor deja de existir. La misma clase de artefacto tiene, por tanto, vida distinta según dónde corrió el Job, y eso no se registra.
- El board de artefactos (`report.Board`) no tiene consumidor de producción: solo `Save` se usa en la TUI y `SaveLineage` en `pandorx run` (`internal/orchestration/app/report/service.go:119-127`; `cmd/pandorx/setup_cmd.go:204`; `internal/orchestration/adapters/tui/chat_commands.go:291-313`).
- Observado en esta estación el 2026-12-19 (solo `du`, sin abrir bases): `~/.pandorx/projects` 457 MB (la mayor, 197 MB), `~/.pandorx/worktrees` 3.6 GB en 123 directorios, `~/.pandorx/jobs` 2.3 MB en 137 logs. No es un benchmark: es evidencia de que nada reclama ese espacio.

### 2.4 Retención y limpieza

- `job prune --before <RFC3339> [--apply]` borra Jobs terminales, sus intentos y eventos, con protecciones por grupo, lote y decisiones hijas (`cmd/pandorx/job_prune.go:14-62`; `internal/project/adapters/sqlite/delegate_job_prune_repository_sqlite.go:19-98`). No toca lineages, `step_records`, `.pandorx/outputs`, logs, parches ni el árbol PDD. La documentación de J12 lo declara: ninguna poda toca `output`, `question`, `user_answer` ni `step_records` (`pdd/progress/job-observability-j12.md:252`).
- `trace prune --before ... [--apply]` solo borra spans (`cmd/pandorx/trace_cmd.go:149-180`; `internal/orchestration/adapters/sqlite/span_store_sqlite.go:104-139`).
- Worktrees: la estrategia por defecto persiste rama y parche y elimina el directorio (`run_flow/worktree_strategy.go:26-80`); al cancelar, `--worktree-retention preserve|cleanup` decide, y los worktrees de ticket o en pausa de revisión nunca se limpian (`run_flow/worktree_retention.go:8-37`; `cmd/pandorx/worker_worktree.go:58-100`; `cmd/pandorx/worker_cmd.go:738-770`). `worktree gc` borra solo worktrees huérfanos, con dry-run (`cmd/pandorx/worktree_cmd.go:19-46`; `run_flow/worktree_gc.go:12-50`).
- Documentos PDD: `pdd move` mueve entre columnas con CAS; `pdd doctor --fix` solo R2 (duplicado activo/archivo), R3 y R4 (`internal/pdd/app/pdd_doctor/service.go:133-160,296-310`). Nada borra `pdd/tasks` ni `pdd/context`.
- Chat: `ClearSession`/`DeleteSession` existen y no tienen llamador de producción; A37 difirió retención y redacción a una unidad de privacidad (`docs/architecture/chat-sessions-a37.md:102,251,377`; `pdd/progress/chat-sessions-a37.md:105-106,213`).
- Sin dueño de retención: `.pandorx/outputs`, `.pandorx/tickets`, `.pandorx/worktrees/*.patch`, `~/.pandorx/jobs`, lineages, steps, recibos y `pdd/active`.

### 2.5 Seguridad de referencia

- **Path traversal real en los bordes.** `SaveKanbanCard` une `col` y `slug` a la raíz sin validarlos; `MoveKanbanCard` hace lo mismo con `fromCol`/`toCol`; `AddArchiveWorkItem` acepta cualquier slug y termina en `os.RemoveAll(srcDir)` (`internal/orchestration/adapters/artifacts/store.go:551-668`). `MaterializeTicket` une el id del ticket al directorio sin confinarlo (`delegate_materializer_fs.go:27-44`), y `export-pdd --slug` llega a `findPDDDocument`, que une el slug a `pdd/<columna>/` (`internal/pdd/app/board/board.go:229-315`). Los callers de hoy pasan valores internos, pero el contrato no lo garantiza.
- **Referencias de contrato sin validar.** `WorkContract.Artifact` es una ruta libre en el ticket (`internal/project/domain/worklog.go:67-87`) que viaja al agente en `next_task` (`internal/orchestration/adapters/delegation/next_task.go:34-39,95-102`) y en el prompt del ticket (`internal/orchestration/app/delegate/service.go:1440-1451`); nadie comprueba que exista, que esté dentro del workspace ni que su contenido sea el que el contrato espera.
- `ReadWorkItem` sí valida el slug con `filepath.IsLocal` (`store.go:433-435`), pero sigue symlinks con `os.Stat`/`os.ReadFile` (`:466,479-494`), igual que `DefaultRoot` (`:95-101`). `SaveArtifact` escribe a través de un directorio symlinkado si existe.
- Precedentes que sí rechazan symlinks: el mirror de memoria (`internal/project/adapters/fs/mirror_writer_fs.go:61-63,106-113`) y las escrituras CAS de PDD (`internal/pdd/app/pdd_doctor/adapters/git/revision_file.go:49-56,95-100`).
- **Contenido sin sanear.** Los spans redactan secretos y truncan a 16 KB con hash y flag (`internal/orchestration/app/trace/spans.go:33,110-134,186-219`); las salidas de step, el output del Job y los markdowns PDD no se sanean ni se acotan antes de persistirse.
- El log de Job sí valida el id (`internal/project/app/delegate_jobs/log.go:148-157`).

### 2.6 Studio y U08

- El frontend de Studio es un mock: tiene tareas, eventos y overview, pero ningún concepto de artefacto o diff (`experiments/studio-wails-poc/frontend/src/tasks/domain/task.ts:1-30`; no hay coincidencias de `artifact` bajo `src`).
- #64 U08 propone partir el alcance: U08a terminales y lifecycle (A45) y U08b artefactos/diff, permisos y referencias (A44) (cuerpo de #64). A46.1 posee el DTO versionado de lectura Task/Run/conversación (#80), y ADR 0033 fija que ese DTO exponga revisión y representación sin serializar structs internos (`docs/decisions/0033-task-revision-and-authority.md:141-144`).
- Hoy el único campo de artefactos que un cliente Studio podría leer es `task_status.Artifacts`: `stepID: <80 bytes de salida>` (`internal/orchestration/adapters/delegation/task_status.go:56,357-366`), truncado por bytes (`:368-374`), sin hash, ruta ni recuperación.

## 3. Brechas y clasificación

| Capacidad | Hoy | Falta |
|---|---|---|
| Tipo de referencia durable | No: texto, ruta o preview | Esquema `artifact_ref/v1`, dueño, hash, media type y errores tipados (WU1) |
| Origen validado | Solo `ReadWorkItem` valida el slug | Confinamiento común a todos los stores y rechazo de symlinks (WU1) |
| Almacén inmutable | Se sobrescribe por etapa; `0644` | Direccionamiento por contenido, escritura idempotente, `0600/0700` (WU2) |
| Procedencia del prompt | `PromptHash` = entrada; manifiesto descartado | Persistir el manifiesto por referencia y `PromptHash` = `prompt_hash` (WU3) |
| Payload acotado | Salidas completas en 3 lugares; baseline por corrección | Referencia + resumen, corte declarado, fallback legacy marcado (WU4) |
| Retención de artefactos | Solo Jobs, spans y worktrees | Poda por store, dry-run por defecto y consciente de referencias (WU5) |
| Lectura de artefactos en Studio | Preview de 80 bytes | DTO solo de referencias + resolución por el dueño (A44.8, condicionada) |
| Redacción de contenido | Spans solamente | Unidad de privacidad (A37), fuera de A44 |

## 4. Disposición de las unidades candidatas

- **A44.1 - Entregada por esta auditoría.** Cumple el mandato de la épica: contratos, identidad, permisos y retención de lo existente, y decide no extender el `ArtifactRef` del tablero.
- **A44.2 - Necesaria, pero se parte.** Su criterio cubre WU1 (referencia + origen validado) y WU2 (persistencia y lectura verifican identidad y hash en recursos temporales). Se mantiene como paraguas de A44.3-A44.7.
- **A44.3 (WU1) - Necesaria:** contrato de referencia y resolución segura.
- **A44.4 (WU2) - Necesaria:** almacén inmutable direccionado por contenido.
- **A44.5 (WU3) - Necesaria:** procedencia del step y `PromptHash` veraz.
- **A44.6 (WU4) - Necesaria:** payload acotado por referencia.
- **A44.7 (WU5) - Necesaria:** retención explícita y poda.
- **A44.8 - Condicionada:** superficie de artefactos de Studio (U08b) tras A46.1 y la decisión de destino de Studio; no se implementa en la cadena actual.
- **Descartadas:** extender el `ArtifactRef` del tablero; un segundo journal de eventos; re-decidir la autoridad de tareas (ADR 0033), el manifiesto de contexto (A42), los presupuestos (A43) o los DTO Task/Run (A46); redacción o borrado por privacidad (unidad de A37).

## 5. Contraste con otras épicas

- **A42:** posee el manifiesto de contexto, sus bloques, presupuestos y compactación (ADR 0034/0045). A44 consume `PromptHash` y persiste el manifiesto por referencia; no redefine campos, ventana ni presupuesto de prompt.
- **A43:** posee los presupuestos de ejecución y su enforcement (ADR 0046). La retención de artefactos no es un presupuesto y A44 no añade gates.
- **A46:** posee el DTO versionado Task/Run/conversación para Studio (#80). A44 posee la semántica de la referencia de artefacto; A46.1 la transporta en su DTO.
- **A37:** posee identidad y orden de la conversación; la retención, redacción o borrado del contenido quedó para una unidad de privacidad. A44 decide retención de artefactos, no redacción.
- **A36:** `ExecutionRun` enlaza Job, Attempt, Lineage y Step como referencias opacas (`internal/project/domain/execution_run.go:80-101`); una referencia de artefacto es un enlace más, no una cardinalidad nueva.
- **A12/J12:** caracterizaron Job/Attempt y la poda de observabilidad; A44 se apoya en `job prune`/`trace prune` y no los re-implementa.

## 6. Riesgos

- **R1 - Hash de bytes no canónicos.** `report.Save` estampa la fecha en el documento (`internal/orchestration/app/report/service.go:98-115,265-277`): el mismo artefacto produce bytes distintos. WU1/WU2 deben hashear los bytes escritos, no una representación con reloj.
- **R2 - Referencia rota presentada como vacío.** WU1 fija errores tipados y prohíbe `("", nil)`; un lector nunca inventa contenido.
- **R3 - Retención que borra lo referenciado.** WU5 poda con dry-run y respeta referencias vivas; el `--force` imprime qué rompe.
- **R4 - Symlink o TOCTOU.** WU1 valida por componente y usa aperturas sin seguimiento; las pruebas usan `t.TempDir()`.
- **R5 - Más espacio por deduplicar mal.** La identidad por contenido deduplica; la retención debe considerar todas las referencias.
- **R6 - Duplicar A42/A46.** El ADR 0047 fija la frontera: A44 posee la referencia, A42 el manifiesto y A46 el DTO de transporte.
- **R7 - Número de ADR ocupado.** 0047 está libre; si otra rama lo toma, se renumera al integrar.
- **R8 - Deriva al trabajo visual de Studio.** A44.8 queda condicionada; esta cadena entrega contrato y stores, no UI.

## 7. Límites

Auditoría estática y de solo lectura sobre `be83e74`: no se ejecutaron proveedores, workers ni tests de código; no se abrió ninguna base del usuario (los tamaños de §2.3 son `du` del sistema de archivos); no se construyó el mock de Studio; los issues se leyeron con `gh` y no se modificó ninguno. Solo se ejecutaron comandos de lectura y la validación del plan. Las citas de tests son fuentes versionadas, no resultados observados.
