# Plan: [A33.1] Contrastar Task de producto con Task PDD y subtareas

Status: progress

## 1. Descripción y alcance

[A33.1] Contrastar Task de producto con Task PDD y subtareas, primera unidad de la épica #67 (Identidad de tareas de producto y PDD, M3).

Tamaño estimado: M (~100-400 líneas).
Estrategia de entrega: Single Pull Request a `develop`, solo documentación (máx. 600 líneas frente a su base inmediata).

El objetivo es decidir si las identidades de tarea existentes deben **separarse y vincularse**, **extenderse** o **fusionarse**, contrastando primero lo que ya existe. La unidad no implementa la decisión, no migra datos y no cambia código de producción, esquema, CLI ni comportamiento.

Fuera de alcance:

- Implementar la revisión inmutable de tarea o `expected_revision`: A33.2 define el contrato y A34.2/A34.3 lo implementan.
- Migrar filas, documentos o payloads.
- Redefinir los modelos de ejecución (job, attempt, lineage); solo se contrasta su relación con la tarea.

## 2. Dependencias previas

- Épica A33 #67; unidad A33.1. Dependencias declaradas: A01 #27 y A07 #33, ambas cerradas.
- ADR 0016 (PDD como metodología y un solo árbol de artefactos), ADR 0027 (índice `board.md` retirado) y ADR 0030 (columnas canónicas; `pdd/tasks/<slug>.md` es la especificación de feature, distinta del documento vivo).
- Auditorías relacionadas ya integradas: `docs/architecture/runtime-characterization-v1.md` (A01), `pdd/review/inventory-runtime-startup-ownership-a31-1.md` y `docs/architecture/runtime-startup-ownership-a31.md` (A31.1), `docs/architecture/job-event-activity-log-contract.md` (A22), `pdd/review/persist-job-attempt-identity-a13.md` (A13), `pdd/review/audit-job-attempt-lineage-a12.md` (A12) y `pdd/review/separate-job-attempt-a08.md` (A08).
- Base observada: `origin/develop` en `98f4c98` (2026-12-17). No se reutiliza el modelo de job/attempt/lineage sin contrastarlo: esta auditoría solo declara su relación con la tarea.

## 3. Specs numeradas

- **S1**: Inventariar los modelos de tarea — Localizar structs, tablas, casos de uso y CLI de cada representación con referencias archivo:línea; incluir WorkLogEntry/BoardTicket, board.Task/Subtask, documentos PDD, referencias de relaciones, WorkItemRef y las ejecuciones job/attempt/lineage.
- **S2**: Contrastar las dimensiones de identidad — Para cada representación registrar clave de identidad, cardinalidad, vocabulario de estados, vínculos con ejecuciones y consumidores; señalar dónde el mismo trabajo recibe claves distintas y dónde dos modelos compiten por el mismo dato.
- **S3**: Registrar lagunas, riesgos y compatibilidad — Documentar vínculos declarados pero no escritos, entradas descartadas por validación, precedencias implícitas y los criterios que cualquier evolución debe preservar sobre tareas existentes (markdown legacy, filas SQLite, payloads JSON, CLI).
- **S4**: Decidir y registrar seguimiento — Comparar separar/vincular, extender y fusionar con la evidencia; recomendar una alternativa sin migración; confirmar o descartar A33.2 y anotar qué necesitan A34, A35, A36 y A46. No implementar.

## 4. Contrato de entrada

- Épica #67 y su criterio para A33.1: comparar separar y vincular frente a extender o fusionar en identidad, cardinalidad, estados, ejecuciones y consumidores.
- Código y documentos de `origin/develop` en `98f4c98`: modelos de tarea, board SQLite, documento PDD, work log, ejecuciones y consumidores.
- Sin acceso a bases de datos reales del usuario ni a datos de proyectos.

## 5. Contrato de salida

- `pdd/tasks/task-identity-audit-a33.md`: ticket de la unidad con contexto, specs, tareas y log.
- `pdd/progress/task-identity-audit-a33.md`: este plan/informe con el inventario, evidencia archivo:línea, lagunas, riesgos, criterios de compatibilidad y unidades siguientes.
- `docs/architecture/task-identity-a33.md`: decisión propuesta (ADR sin migración) con alternativas separar/vincular, extender y fusionar, y recomendación.
- `docs/decisions/0033-task-revision-and-authority.md`: ADR de revisión y autoridad de tarea (A33.2) con el contrato de `expected_revision`, la semántica de conflicto y los criterios de A34.2/A34.3, A36.1 y A46.1.
- No se modifica código de producción ni se ejecutan migraciones o pruebas destructivas.

## 6. Seguridad y resiliencia

Auditoría read-only del código, documentos y nombres de tests existentes. No se abren bases reales, no se ejecutan workers ni providers, no se manipulan procesos del usuario y no se crean fixtures persistentes. No se requieren pruebas destructivas.

- Destructive Testing Plan:
  No destructive tests. Read-only source inspection inside the worktree; the user's project SQLite database is never opened and no runtime process is started.

## 7. Archivos afectados

- `pdd/tasks/task-identity-audit-a33.md` (nuevo)
- `pdd/progress/task-identity-audit-a33.md` (nuevo)
- `docs/architecture/task-identity-a33.md` (nuevo)
- `docs/decisions/0033-task-revision-and-authority.md` (nuevo, A33.2)

## 8. Inventario y evidencia

### 8.1 Representaciones de "tarea" encontradas

Hay seis representaciones con nombre o concepto de tarea, más un índice de referencias. No son siete modelos de dominio: son capas distintas que a veces comparten el mismo slug y a veces no.

**A. Documento de feature PDD (`pdd/tasks/<slug>.md`)**

- Lo genera `plan_scaffold.GenerateTaskContent`: `# Task:`, `Slug:`, `Status: active`, `Date:`, `## Context`, `## Specs` (S1..Sn), `## Tasks` (T1..Tn con checkbox) y `## Log` (L1..Ln) (`internal/pdd/app/plan_scaffold/service.go:222-277`).
- Lo escribe junto con el plan `pandorx pdd scaffold` (`cmd/pandorx/plan_cmd.go:57-157`; `ScaffoldService.Scaffold` en `internal/pdd/app/plan_scaffold/service.go:282-335`).
- ADR 0030 lo distingue explícitamente del documento vivo: `pdd/tasks/<slug>.md` es la especificación de feature (`docs/decisions/0030-pdd-kanban-canonical-columns.md:25`).
- Su `Status: active` no pertenece al vocabulario canónico de columnas: 31 ficheros de `pdd/tasks/` usan `active` (grep sobre el worktree).
- Es parseado por búsqueda (`internal/project/app/search/pddsearch/pddsearch.go:104-162`) y por relaciones (`internal/project/app/relations/pdd_index.go:88-154`).
- No entra en el board SQLite: `ImportPDDMarkdown` solo recorre `pdd/{plan,progress,review,archive}` (`internal/pdd/app/board/board.go:100-150`), y `pandorx pdd list/read` solo lee columnas (`internal/orchestration/adapters/artifacts/store.go:296-424`, `:428-...`).

**B. Documento vivo PDD (`pdd/{plan,progress,review,archive}/<slug>.md`)**

- Columnas canónicas y valor de `Status:` por columna (`internal/pdd/domain/pdd.go:10-24`; ADR 0030 `docs/decisions/0030-pdd-kanban-canonical-columns.md:16-29`).
- Lo mueve `pandorx pdd move` con `git mv` y cambio solo de `Status:` (`cmd/pandorx/pdd_cmd.go:31-116`). Rechaza slug ausente o duplicado entre columnas (`:118-133`) y documentos con más de un campo Status en la región de metadatos (`:90-92`), pero no detecta ediciones concurrentes.
- Lo diagnostica `pandorx pdd doctor` con R1-R4 (`cmd/pandorx/pdd_cmd.go:136-225`; `internal/pdd/app/pdd_doctor/service.go:15-19`).
- Lo valida `pandorx pdd validate plan|review` (`cmd/pandorx/consolidate.go:41-49`; secciones canónicas en `internal/orchestration/domain/pdd_plan_validator.go:22-38` y `:404-406`).
- Lo leen el store de artefactos (`internal/orchestration/adapters/artifacts/store.go:296-424`) y el resolvedor de delegate por fichero (`internal/orchestration/app/delegate/service.go:1073-1161`).

**C. Board PDD en SQLite (`tasks` y `subtasks`)**

- `board.Task` (`internal/pdd/app/board/board.go:38-50`) y `board.Subtask` (`:53-66`); el puerto `Repository` expone upsert y consultas (`:69-75`).
- Tablas `tasks` y `subtasks` con FK `ON DELETE CASCADE` (`internal/shared/platform/sqlite/schema_workspace.go:321-352`).
- El adaptador deriva `Task.ID = "task-"+slug` (`internal/pdd/adapters/sqlite/board_store_sqlite.go:39-41`) y `Subtask.ID = "<taskID>-sub-<seq>"` (`:137-139`); ambos upserts sobrescriben sin revisión esperada (`:51-68`, `:152-166`).
- La CLI es `pandorx task` (`cmd/pandorx/task_cmd.go:14-28`): create (`:30-69`), list (`:71-108`), show (`:110-155`), subtask (`:157-208`), import-pdd (`:210-242`) y export-pdd (`:244-277`).
- Import/export markdown en `board.ImportPDDMarkdown` (`internal/pdd/app/board/board.go:100-150`) y `board.ExportPDDMarkdown` (`:172-213`); el render añade subtareas y veredicto al plan (`:228-250`).
- Delegate lo consume por el puerto `PDDTaskReader` (`internal/orchestration/app/delegate/ports.go:40-42`) al resolver un ticket (`internal/orchestration/app/delegate/service.go:1029-1042`) y al reanudar una revisión (`:801-844`).
- Se cablea al mismo SQLite del proyecto que el work log (`internal/orchestration/adapters/cli/delegation_composition.go:146-161`).

**D. Work log de producto (la "Task de producto" en `internal/project/domain`)**

- No existe un tipo llamado `Task`: la tarea de producto es un `WorkLogEntry` de `Kind: task` (`internal/project/domain/worklog.go:109-173`), con `WorkKind` (`:22-41`), `WorkStatus` (`:44-55`), `WorkContract` (`:65-88`) y `WorkSpec` (`internal/project/domain/work_spec.go:26-50`).
- Se persiste append-only en `project_work_log` (`internal/shared/platform/sqlite/schema_workspace.go:122-131`), con cursor en `project_state` (`:133-137`).
- La vista de board deriva `BoardTicket` (Ready/Waiting/Taken) sin escribir el log (`internal/project/app/worklog/board.go:12-27`, `:45-90`); el servicio registra y resume (`internal/project/app/worklog/service.go:37-52`, `:85-118`). `ParseSpec` convierte markdown en `WorkSpec` (`internal/project/app/worklog/spec.go:66-172`).
- Repositorio: `AppendWorkEntry`, `LatestWorkEntries` y `LatestOpenEntry` (`internal/project/adapters/sqlite/project_repository_sqlite.go:274-389`). `ClaimHandoff` inserta como máximo un handoff por ticket en una transacción (`internal/project/adapters/sqlite/handoff_sqlite.go:14-68`).
- Identidad: el trabajo de producto recibe `wl_<hex>` aleatorio (`internal/project/domain/worklog.go:94-100`); un ticket PDD resuelto por delegate usa el slug como ID (`internal/orchestration/app/delegate/service.go:1038-1040`, `:1114-1120`).
- Superficie CLI/MCP: `pandorx pdd next --role` (`cmd/pandorx/pdd_items.go:16-18`, `:51-69`) llama a `NextTask` (`internal/orchestration/adapters/delegation/next_task.go:42-133`); `pandorx status` muestra el board reciente (`cmd/pandorx/project_status_cmd.go:178-239`) y lo cruza con los work items por slug derivado del título (`internal/project/app/status/service.go:54-74`).
- El dominio prohíbe copiar el estado de una ejecución en la entrada: pruebas `internal/project/domain/worklog_role_probe_test.go:74-94` y `internal/project/domain/worklog_contract_probe_test.go:92-113`.

**E. Ejecuciones (job, attempt, lineage, step)**

- `DelegateJob` (`internal/project/domain/delegate_job.go:32-...`): `TicketID` (`:81-83`), estado (`:104-105`); tabla `delegation_jobs` (`internal/shared/platform/sqlite/schema_workspace.go:139-178`).
- `DelegateAttempt` separa el intento del job y de la lease (`internal/project/domain/delegate_attempt.go:9-43`).
- Grupo y evento durable `DelegateJobGroup`/`DelegateJobEvent` (`internal/project/domain/delegate_group.go:42-71`).
- `Lineage` contiene la ejecución de un flujo (`internal/orchestration/domain/lineage.go:34-111`), con `PDDGatePolicy` y `SQLitePlanSlug` (`:69-74`) y `ReviewJobID` (`:103`).
- Proyección de estado `task_status` (`internal/orchestration/adapters/delegation/task_status.go:23-81`), que distingue job (`job-...`) de lineage (`:89-95`).
- El job se crea con `TicketID` del ticket resuelto (`internal/orchestration/app/delegate/service.go:290-319`); la revisión relee el plan por `SQLitePlanSlug` (`:801-844`); `ticketCompleted` consulta el board del work log por `job.TicketID` (`cmd/pandorx/worker_cmd.go:427`, `:876-896`).
- La delegación hija propone unidades con `Ticket` y un checkpoint derivado de job+step+propuesta (`internal/project/domain/child_delegation.go:14-50`).

**F. Referencias e índices (no son tareas, pero las nombran)**

- Relaciones: kinds `pdd_feature`, `pdd_task`, `pdd_spec`, `pdd_work_item`, `pdd_plan`, `pdd_apply`, `pdd_review` (`internal/project/app/relations/types.go:23-36`), persistidos en `project_relations` (`internal/shared/platform/sqlite/schema_workspace.go:106-120`).
- `pdd_index.ScanPDD` indexa `pdd/tasks/*.md` como feature y sus `## Tasks`/`## Specs` como `feature#T1`/`feature#S1` (`internal/project/app/relations/pdd_index.go:29-154`).
- Artefactos: `WorkItemRef` y `WorkItemContent` (`internal/orchestration/adapters/artifacts/store.go:281-294`), con `ListWorkItems` (`:296-424`) y `ReadWorkItem` (`:428-...`).
- Búsqueda: `TaskItem`/`SpecItem` con `Feature`, `Filepath` y `LineNumber` (`internal/project/app/search/pddsearch/pddsearch.go:14-32`).

### 8.2 Contraste por dimensión

| Dimensión | Task de producto (worklog) | Task PDD (board SQLite) | Subtask PDD | Documento PDD (`tasks/` y columnas) |
|---|---|---|---|---|
| Identidad | `WorkLogEntry.ID`: `wl_<hex>` para trabajo de producto; slug para tickets PDD resueltos; `Seq` es contador del store. | `Task.ID = task-<slug>`; `Slug` único; estado por fila. | `Subtask.ID = <taskID>-sub-<seq>`; FK a la tarea. | Slug = nombre de fichero; la columna (o el `Status:`) completa la identidad; `tasks/<slug>.md` y `<columna>/<slug>.md` comparten slug sin regla escrita. |
| Cardinalidad | Log append-only: un ticket puede tener N entradas y N handoffs, pero `ClaimHandoff` limita a un handoff por dependencia. | 1 tarea : N subtareas (FK). Una fila por slug. | N por tarea, ordenadas por `seq`. | Convención 1:1 entre `tasks/<slug>.md` y el documento vivo por slug; no se valida. Un feature declara N specs y N tareas de checklist. |
| Estados | `open`, `in_progress`, `done`, `blocked`; el board deriva Ready/Waiting/Taken. | `plan`, `progress`, `review`, `done`. | `pending`, `in_progress`, `done`, `failed`, `skipped` (sin review). | Columna + `Status:` canónico; `pdd/tasks` usa además `active` (31 ficheros); hay valores libres como `approved (validado por el humano...)` (3 findings R4 de `pandorx pdd doctor`). |
| Ejecuciones | No copia estado de ejecución (invariante probado). El handoff marca "tomado"; `job.TicketID` apunta a la entrada. | `LineageID` y `ChatSessionID` existen pero ningún escritor de producción los rellena; `ReviewVerdict` sí se renderiza al exportar. | `JobID` y `StepID` existen pero ningún escritor de producción los rellena. | `PDDGatePolicy` y `SQLitePlanSlug` viven en el lineage, no en el documento. |
| Consumidores | `pdd next`, `pandorx status`, delegate (`Board`), worker (`ticketCompleted`). | `pandorx task`, delegate (`PDDTasks`), import/export markdown. | `pandorx task subtask/show`, export markdown. | `pdd move/doctor/validate/list/read/search`, delegate por fichero, índice de relaciones, búsqueda, status. |

### 8.3 Vínculos actuales entre representaciones

- **Slug**: es el único hilo común entre `pdd/tasks/<slug>.md`, `pdd/<columna>/<slug>.md`, el board (`task-<slug>`) y el ticket PDD del worklog (ID = slug). No hay tipo ni tabla de identidad: es una convención de strings.
- **Job → ticket**: `DelegateJob.TicketID` guarda el ID de la entrada del work log (`internal/orchestration/app/delegate/service.go:294-307`).
- **Lineage → board**: `Lineage.SQLitePlanSlug` guarda el slug del plan SQLite para reanudar la revisión (`internal/orchestration/domain/lineage.go:73-74`; `service.go:542-546`, `:594`).
- **Lineage → plan**: `Lineage.PDDGatePolicy` se deriva del plan y condiciona los gates (`internal/orchestration/domain/lineage.go:69-71`; `internal/orchestration/app/delegate/service.go:1038-1042`).
- **Board → worklog en `status`**: se cruzan por `orchestration.Slug(ticket.Entry.Title)` comparado con el slug del `WorkItemRef` (`internal/project/app/status/service.go:58-73`). Es un join por título, no por ID.
- **Subtask → ejecución**: declarado en columnas (`job_id`, `step_id`) y nunca escrito en producción (grep sobre `internal/pdd` y `cmd/pandorx`: solo el store las lee/escribe).
- **Tarea → lineage**: declarado en `tasks.lineage_id` y `tasks.chat_session_id`, y nunca escrito fuera del store: los upserts de la CLI y del import no los pasan.

### 8.4 Lagunas verificadas

1. **No hay identidad canónica.** El mismo trabajo puede ser `X`, `task-X`, `X#T1`, `wl_...`, `job-...`, `da_...` o un lineage hex; cada consumidor elige su clave (`board.go:38-66`; `worklog.go:94-100`; `board_store_sqlite.go:39-41`, `:137-139`; `project_repository_sqlite.go:288-318`).
2. **Precedencia implícita en delegate.** `resolveTicket` busca SQLite, luego work log, luego markdown (`internal/orchestration/app/delegate/service.go:1024-1069`). Una fila SQLite obsoleta puede sombrear un documento markdown más nuevo; la única validación es que el estado del board sea plan o progress (`:1035-1037`).
3. **Import/export sin autoridad declarada.** `import-pdd` sobrescribe por `ON CONFLICT(slug)` (`board.go:134-144`; `board_store_sqlite.go:51-68`) y `export-pdd` reescribe el markdown del documento vivo con el contenido del board más subtareas y veredicto (`board.go:198-211`, `:228-250`). Ambas direcciones pueden perder ediciones humanas.
4. **Duplicados por slug no detectados en import.** `pdd move` rechaza un slug en dos columnas (`cmd/pandorx/pdd_cmd.go:81-83`), pero `import-pdd` recorre las cuatro columnas y la última gana en SQLite (`board.go:102-148`).
5. **Vocabularios de estado incompatibles.** `pdd/tasks` usa `active`; las columnas usan plan/progress/review/done; el worklog usa open/in_progress/done/blocked; el job y el lineage tienen sus propias máquinas de estado (`internal/pdd/domain/pdd.go:19-24`; `worklog.go:44-55`; `delegate_job.go:104-105`; `internal/shared/domain/state.go:44-53`).
6. **Escrituras del worklog descartadas en silencio.** `run_flow.recordWork` envía `kind=orchestrator_cost` y `status` igual al estado del lineage (`planning`, `approved`, ...) (`internal/orchestration/app/run_flow/service.go:293-311`, `:634`). `WorkLogEntry.Validate` solo admite los kinds y statuses del dominio (`internal/project/domain/worklog.go:190-203`) y el error se ignora (`_ =`), así que esas entradas no se persisten.
7. **Campos de enlace muertos.** `tasks.lineage_id`, `tasks.chat_session_id`, `subtasks.job_id` y `subtasks.step_id` prometen trazabilidad que ningún escritor de producción produce (`schema_workspace.go:321-352`; `board_store_sqlite.go:51-68`, `:152-166`).
8. **Dos modelos de subtarea sin reconciliación.** El checklist `## Tasks` (T1..Tn) se parsea dos veces para índices (`pdd_index.go:117-154`; `pddsearch.go:104-162`) mientras `subtasks` es una tabla aparte que solo se llena a mano (`cmd/pandorx/task_cmd.go:157-208`).
9. **Sin revisión ni control de concurrencia.** No existe `revision`/`expected_revision` en el dominio PDD, el worklog ni el esquema `tasks` (grep sin resultados); `UpsertTask` sobrescribe siempre (`board_store_sqlite.go:51-68`) y `pdd move` solo detecta campos Status duplicados dentro del documento (`cmd/pandorx/pdd_cmd.go:90-92`).
10. **`pandorx pdd next` no reparte tareas PDD.** Reparte tickets del work log de producto (`cmd/pandorx/pdd_items.go:16-18`, `:51-69`), mientras `pandorx task` administra el board PDD (`cmd/pandorx/task_cmd.go:14-28`). El nombre `pdd` cubre dos sistemas distintos.
11. **Lecturas divergentes del mismo workspace.** `pandorx pdd list` (columnas, `store.go:296-424`), `pandorx task list` (SQLite, `task_cmd.go:71-108`), `pandorx pdd search tasks` (markdown `tasks/` y columnas, `pddsearch.go:53-102`) y `pandorx status` (columnas + worklog, `project_status_cmd.go:178-239`) pueden mostrar conjuntos distintos.
12. **`pdd/tasks` no participa del ciclo de vida.** No lo importa el board, no lo mueve `pdd move`, no lo revisa `pdd doctor`; solo lo indexan búsqueda y relaciones.

### 8.5 Riesgos

- **Ejecución de un plan obsoleto** si el board SQLite sombrea el markdown actualizado en `resolveTicket` (laguna 2).
- **Pérdida de ediciones humanas** por `export-pdd` o por `import-pdd` que colapsa columnas duplicadas (lagunas 3 y 4).
- **Estado de proyecto incompleto** por entradas de worklog descartadas silenciosamente (laguna 6).
- **Trazabilidad aparente**: campos de enlace muertos y joins por título pueden hacer creer que una tarea, un job y un lineage están conectados cuando no lo están (lagunas 5, 7, 9).
- **Migración futura costosa**: el payload del worklog es JSON con esquema rígido `pandorx.work_log_entry/v1` y `Validate` rechaza otros esquemas (`worklog.go:177-241`); fusionar exigiría migrar datos históricos o convivir con dos formatos.
- **Doble fuente de verdad** para subtareas y estado de PDD (lagunas 8, 11): cualquier DTO nuevo (A46) heredaría la ambigüedad si no se decide antes.

### 8.6 Criterio de compatibilidad con tareas existentes

Cualquier evolución posterior (A33.2, A34) debe preservar:

1. **Markdown PDD legacy**: documentos en `plan`, `progress`, `review`, `archive` y `active/<slug>/{plan,apply,review}.md` siguen siendo legibles; A33 no mueve ficheros.
2. **Filas SQLite existentes**: `tasks`/`subtasks` conservan `id`, `slug`, `status`, `title` y `plan_markdown`; columnas nuevas deben ser nullables con default y tener upgrade/rollback documentado en base temporal (A34.2).
3. **Contratos CLI observables**: `board.Task`/`Subtask`, `WorkItemRef`, `BoardTicket`, `NextTaskTicket` y `TaskStatusOutput` son salidas que consumidores y tests leen; cambios solo aditivos o versionados.
4. **Payload del worklog**: entradas históricas `pandorx.work_log_entry/v1` deben seguir validando y leyendo; un v2 debe ser legible en paralelo, nunca reinterpretar el v1.
5. **Gramática de `pdd/tasks`**: las líneas `S<n>.`, `T<n>:` y `L<n>:` son consumidas por regex en dos paquetes (`pddsearch.go:48-51`; `pdd_index.go:21-24`); cambiarla exige actualizar ambos y migrar documentos.
6. **Resolución de ticket**: `delegate` debe seguir aceptando slug, `pdd/<columna>/<slug>.md` y `pdd/active/<slug>/plan.md` (`service.go:1123-1161`).
7. **Layout ADR 0030**: un documento vivo por work item, una sola columna canónica; `tasks/<slug>.md` no sustituye al documento vivo.
8. **Fixture de compatibilidad** (lo pide A34.1): una tarea de ejemplo en cada representación con el mismo slug y otra con distinto slug, para probar ida y vuelta import/export, join de `status` y resolución de delegate.

### 8.7 Pruebas existentes a consultar

No se ejecutaron tests en esta unidad documental; se referencian por nombre.

- `internal/pdd/adapters/sqlite/board_store_sqlite_test.go`: upsert de tarea/subtarea, `AllRequiredSubtasksDone` e import idempotente.
- `internal/shared/platform/sqlite/phoenix_pdd_schema_test.go`: FK de `subtasks` y `ON DELETE CASCADE`.
- `internal/project/adapters/sqlite/handoff_sqlite_test.go`: un solo handoff por ticket bajo concurrencia.
- `internal/project/domain/worklog_role_probe_test.go` y `worklog_contract_probe_test.go`: vocabulario del worklog y ausencia de estado de ejecución.
- `internal/orchestration/app/delegate/pdd_ticket_test.go`: resolución de slug/path en todas las columnas y `active/`.
- `internal/pdd/app/plan_scaffold/service_test.go`: generación y validación del documento `tasks/` + plan.
- `cmd/pandorx/task_cmd_test.go`, `pdd_move_cmd_test.go`, `pdd_doctor_columns_test.go`: CLI del board y del documento vivo.

## 9. Decisión, unidades siguientes y límites

### 9.1 Decisión recomendada

**Separar y vincular**: mantener los modelos separados (board PDD mutable, work log append-only, documentos PDD como fuente documental) y definir un contrato explícito de identidad y vínculos entre ellos. No se recomienda extender un modelo para absorber al otro ni fusionarlos. El razonamiento completo y las alternativas están en `docs/architecture/task-identity-a33.md`.

Resumen de por qué:

- El board PDD y el work log tienen semánticas de almacenamiento opuestas (upsert mutable frente a log append-only) y vocabularios de estado distintos; fusionarlos fuerza a uno a perder su invariante.
- Las pruebas de dominio del worklog prohíben copiar estado de ejecución (`worklog_contract_probe_test.go:92-113`), y el board ya mezcla `lineage_id`, `chat_session_id` y `review_verdict` en la fila de tarea (`schema_workspace.go:321-332`).
- Los consumidores actuales son distintos (kanban/CLI/documentos frente a agentes/`next_task`/delegate) y una fusión rompería contratos observables.
- El vínculo ya existe de forma parcial (slug, `TicketID`, `SQLitePlanSlug`); lo que falta es hacerlo explícito y con una autoridad declarada, no unificar tipos.

La decisión es una propuesta: la issue pide ADR propuesto sin migración y la aprobación humana queda pendiente.

### 9.2 A33.2: completada (contrato en ADR 0033)

A33.2 ("Definir revisión inmutable de tarea y conflictos") se ejecutó sobre este mismo work item y queda resuelta por `docs/decisions/0033-task-revision-and-authority.md`: cubre ambos lados mutables (la fila `tasks` del board y el documento vivo markdown) con una regla de autoridad explícita (markdown manda sobre `Status`; SQLite es espejo derivado reconstruible por import) y CAS con `expected_revision` en toda escritura. El work log append-only queda fuera: cada entrada es inmutable y el handoff ya se reclama de forma atómica (`handoff_sqlite.go:14-68`). El resumen del contrato y los criterios que reciben A34.2/A34.3, A36.1 y A46.1 están en §10.

### 9.3 Unidades siguientes: qué confirma o descarta esta auditoría

| Unidad | Fuente | Lectura de esta auditoría |
|---|---|---|
| A34.1 | #68 | **Confirmada.** El inventario y el criterio de compatibilidad de §8.6 son su punto de partida; debe añadir el fixture y los contratos CRUD. |
| A34.2 | #68 | **Desbloqueada por A33.2.** Implementa la migración aditiva de `revision` y el fixture de compatibilidad definidos en ADR 0033; el worklog v1 no se reinterpreta. |
| A34.3 | #68 | **Desbloqueada por A34.2.** Implementa el caso de uso CAS, el error tipado de conflicto y los flags CLI del contrato. |
| A35.1 / A35.2 | #69 | **No decidible aquí.** El refinamiento versionado se apoya en una tarea con revisión (A33.2/A34.2) y en diálogo (A37.1); esta auditoría solo confirma que hoy no hay revisión que aprobar. |
| A36.1 | #70 | **Confirmada e informada.** El contrato debe distinguir tarea, revisión congelada, job, intento, linaje y step; hoy el lineage carga `PDDGatePolicy`/`SQLitePlanSlug` y el job carga `TicketID` sin una revisión congelada (lineage.go:69-74; delegate_job.go:81-83). ADR 0033 exige que la ejecución registre `(slug, representación, revisión)` al arrancar. |
| A36.2 / A36.3 | #70 | **No decidibles aquí.** Dependen de A34.2 y de A40/A39 según sus criterios. |
| A46.1 | #80 | **Confirmada.** Un cliente Studio vería hoy al menos `board.Task`, `board.Subtask`, `WorkLogEntry`, `BoardTicket`, `NextTaskTicket`, `DelegateJob`, `TaskStatusOutput` y `WorkItemRef`, sin DTO estable. ADR 0033 fija que el DTO versionado exponga `revision`, representación y `expected_revision` en escrituras. |
| A46.2 | #80 | **No decidible aquí.** Depende de A38.1 y A40.1. |
| A44 (artefactos y referencias) | #78 | **Adyacente, no dependencia.** `WorkItemRef` y los kinds de relaciones son capas de referencia; esta auditoría no las decide. |

No se descarta ninguna unidad de las que dependen de A33: la auditoría confirma que las identidades múltiples existen y que A33.2/A34.1/A36.1/A46.1 tienen trabajo real. Lo que no puede decidir es el alcance de las que dependen de otras épicas.

### 9.4 Preguntas resueltas por A33.2

Todas las preguntas abiertas de la auditoría tienen decisión del propietario en ADR 0033:

| Pregunta | Decisión |
|---|---|
| 1. Identidad canónica | El slug. Un ID opaco con slug como alias se evalúa en una unidad posterior. |
| 2. Board SQLite frente a markdown | Markdown de las columnas es fuente de verdad del `Status`; SQLite es espejo derivado reconstruible por import. |
| 3. `pandorx task` bajo `pandorx pdd` | No ahora: es un cambio CLI aparte con su propia ventana de compatibilidad. |
| 4. Subtareas SQLite | Derivadas de `## Tasks`, dirección única markdown → SQLite. |
| 5. Entradas de worklog descartadas | Se corrigen dentro de A34 sin reinterpretar el payload v1. |
| 6. Alcance de A33.2 | Ambos lados (markdown y espejo SQLite) con la regla de autoridad. |
| 7. `pdd/tasks/*.md` en el board | Fuera: ADR 0030 lo mantiene como especificación de feature distinta del documento vivo. |

### 9.5 Límites de A33.1

- Auditoría de código y documentos; no se ejecutaron tests, no se abrieron bases reales y no se lanzaron procesos.
- La evidencia es de `origin/develop` en `98f4c98`; cambios posteriores no se consideran.
- `pandorx pdd doctor` se ejecutó en el worktree solo para observar hallazgos preexistentes (3 findings R4 por `Status` libre en `pdd/progress`), sin `--fix`.
- Las decisiones sobre A35, A36, A46 y A44 pertenecen a sus épicas; aquí solo se registra qué necesita cada una de la identidad de tarea.

## 10. Unidad A33.2: contrato de revisión y autoridad

### 10.1 Decisiones registradas

A33.2 se completó como unidad de definición. El contrato completo, con alternativas descartadas y consecuencias, está en `docs/decisions/0033-task-revision-and-authority.md`. Resumen:

- **Identidad:** slug canónico para trabajo PDD; `task-<slug>` es la representación del board y `wl_<hex>` sigue siendo la identidad del trabajo de producto.
- **Autoridad:** el documento vivo markdown manda sobre `Status`; la fila SQLite es espejo y no puede sombrear un documento existente. Un `Status` de board divergente bloquea `export-pdd`.
- **Revisión:** `Revision: <n>` en la región de metadatos del markdown (ausente = 0) y `tasks.revision INTEGER NOT NULL DEFAULT 0` en SQLite. Una revisión por work item (tarea + subtareas); cada escritura aceptada que cambia estado fija `expected_revision + 1`, y una escritura sin cambios no incrementa.
- **Conflicto:** CAS en una sección crítica; si la revisión no coincide no se escribe nada y se devuelve un error tipado con `slug`, representación, esperada y actual. La CLI sale con error y el JSON/MCP usa el código estable `revision_conflict`. Sin reintento automático, merge ni `--force`.
- **Alcance:** ambos lados mutables; el work log append-only queda fuera.
- **CLI:** `pandorx task` se mantiene por ahora.
- **Subtareas:** derivadas de `## Tasks`; se preservan los campos de ejecución y no se inventan filas.
- **Worklog:** las entradas descartadas en silencio se corrigen en A34.
- **`pdd/tasks`:** fuera del board, confirmado por ADR 0030.

### 10.2 Criterios que reciben las unidades siguientes

- **A34.2:** migración aditiva v12 → v13 probada en base temporal con upgrade y rollback; fixture de compatibilidad (mismo slug en markdown y SQLite, solo SQLite, solo markdown); `pdd doctor` reporta `Revision:` duplicada o no numérica; límite int64 y rechazo de desbordamiento.
- **A34.3:** caso de uso CAS para markdown y espejo; error tipado; pruebas de dos escritores con la misma revisión (uno gana), escritura sin cambios, campos duplicados o inválidos, import atómico ante conflicto, export que rechaza `Status` divergente y `resolveTicket` que prefiere markdown; flags y salida de la CLI.
- **A36.1:** distinguir tarea, revisión congelada, job, intento, linaje y step; la ejecución registra `(slug, representación, revisión)` y la revisión compara la actual con la congelada para reportar deriva.
- **A46.1:** DTO versionado con `slug`, `revision`, `status`, representación y timestamps; escrituras con `expected_revision`; conflicto con `actual_revision`; sin serializar structs internos.

### 10.3 Límites de A33.2

- Unidad de definición: no se modificó código de producción, no se ejecutaron migraciones y no se usaron bases de datos reales.
- No se implementan los flags, la columna SQLite ni el parseo de `Revision:`; eso pertenece a A34.2/A34.3.
- No se decide el ID opaco, el movimiento de `pandorx task` bajo `pandorx pdd`, ni una tabla de historial de revisiones.
