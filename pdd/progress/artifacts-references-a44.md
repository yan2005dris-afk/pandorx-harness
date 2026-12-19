# Plan: [A44] Artefactos y referencias: identidad, resolución y retención

Slug: artifacts-references-a44
Status: proposed
Fecha: 2026-12-19
Epic: [#78](https://github.com/yan2005dris-afk/pandorx-harness/issues/78)
Base: `origin/develop` `be83e74` · Worktree: `.pandorx/worktrees/a44-artifacts-audit` (`feat/a44-artifacts-audit`)
Auditoría: `docs/architecture/artifacts-references-a44.md`
ADR: `docs/decisions/0047-artifact-identity-and-references.md`
Ticket: `pdd/tasks/artifacts-references-a44.md`

## 1. Descripción y alcance

A44.1 queda entregada por la auditoría de este PR: inventaría los artefactos de ejecución, sus referencias, sus stores y su retención, y decide no extender el `ArtifactRef` del tablero. A44.2 es necesaria pero su criterio mezcla identidad/referencia con persistencia/lectura verificada; se descompone en WU1-WU5. A44.8 (Studio U08b) queda condicionada a A46.1 y a la decisión de destino de Studio. El ADR 0047 fija el contrato.

Alcance: documentar y decidir; mapear cada criterio de la épica a evidencia o WU; proponer unidades con alcance y tamaño; contrastar con A42, A43, A46, A37, A36 y A12/J12 para no duplicar. Fuera de alcance: implementar las WUs; redacción o borrado por privacidad; re-decidir documentos vivos, manifiesto de contexto, presupuestos o DTO Task/Run; implementar la UI de Studio; crear issues individuales; cerrar #78 ni issues relacionados.

Tamaño estimado: L (~2,050-2,600 líneas con pruebas para las WUs; esta entrega documental es S, ~420-450 líneas).
Estrategia de entrega: Stacked PRs por Work Unit (WU1..WU5), cada una ≤600 líneas contra su base inmediata; esta entrega documental es un solo commit medido.

## 2. Dependencias previas

Verificado en `origin/develop` `be83e74`:

| Capacidad | Dónde existe hoy |
|---|---|
| Salida sellada por step | `internal/orchestration/domain/receipt.go:87-183`; `internal/orchestration/app/run_flow/step_record.go:32-71` |
| Persistencia de lineage y steps | `internal/orchestration/adapters/sqlite/lineage_store_sqlite.go:37-170`; `internal/shared/platform/sqlite/schema_workspace.go:8-43` |
| Job durable y su salida | `internal/project/domain/delegate_job.go:30-192`; `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:31-98,773-800` |
| Referencia `previous_output` y lectura | `internal/orchestration/app/run_flow/previous_output.go:18-52`; `internal/orchestration/adapters/cli/cli_lineage.go:39-104` |
| Árbol PDD y documentos vivos | `internal/orchestration/adapters/artifacts/store.go:90-668`; ADR 0016/0030/0033 |
| Manifiesto de contexto | `internal/orchestration/app/run_flow/context_package.go:55-616`; ADR 0034/0045 |
| Worktrees, parches y retención | `internal/orchestration/app/run_flow/worktree.go:362-598`; `worktree_retention.go:8-37`; ADR 0037/0038 |
| Poda de Job y spans | `cmd/pandorx/job_prune.go:14-62`; `cmd/pandorx/trace_cmd.go:149-180` |
| DTO y superficie de Studio | `internal/orchestration/adapters/delegation/task_status.go:22-101`; `experiments/studio-wails-poc/frontend/src/tasks/`; #64/#80 |

A44.1 está entregada. A44.2 depende de A36.1 (ExecutionRun, ya integrado) y de este plan aprobado. A42 posee el manifiesto; A46 el DTO de Studio; A37 la privacidad del contenido. Se cita la frontera, no se implementa. Se requiere aprobación humana antes de implementar cualquier WU.

## 3. Specs numeradas

- **S1 - Referencia tipada.** `pandorx.artifact_ref/v1` con dueño, hash, media type, tamaño y fecha; sin ruta ni contenido.
- **S2 - Resolución por el dueño.** El consumidor pide contenido al dueño; la referencia no autoriza; dueño desconocido es error tipado.
- **S3 - Identidad e inmutabilidad.** SHA-256 de los bytes exactos; escritura idempotente; sin update ni overwrite; cambio = artefacto nuevo.
- **S4 - Origen validado.** Confinamiento a la raíz del store; sin `..`, absolutas, symlinks ni reparse points que escapen; permisos mínimos.
- **S5 - Payload acotado.** Job/Step llevan resumen y referencia; fallback inline legado marcado; corte declarado con bytes y hash de la fuente.
- **S6 - Procedencia del prompt.** `PromptHash` = `prompt_hash` del paquete en steps nuevos; manifiesto persistido por referencia; registros viejos conservan identidad.
- **S7 - Errores tipados.** No encontrado, corrupto, dueño desconocido y retención rechazada; nunca vacío con éxito.
- **S8 - Retención explícita.** Clase por store; poda con dry-run por defecto, corte y `--apply`; nunca borra contenido referenciado sin `--force` declarado.
- **S9 - Compatibilidad y gobernanza.** Esquemas aditivos; DTO de Studio solo con referencias; sin MCP nuevo; ningún código cierra issues.

## 4. Contrato de entrada

Épica #78 leída completa; issues #64 (U08) y #80 (A46) leídas; auditorías A42, A43, A37, A33, A36 y ADR 0016/0030/0033/0034/0040/0045/0046 como frontera. Base `origin/develop` `be83e74` en el worktree `a44-artifacts-audit`. Se inspeccionan código, tests y documentos existentes; no se requiere credencial, proveedor ni servicio externo. No se abren bases del usuario.

## 5. Contrato de salida

Este PR entrega la auditoría con citas archivo:línea, el ADR 0047, el ticket `pdd/tasks/artifacts-references-a44.md` y este plan. Las WUs futuras entregan el contrato de referencia y resolución segura, el almacén inmutable, la procedencia del step, el payload acotado y la poda de artefactos. No se promete la UI de Studio, redacción de contenido ni el cierre de la épica.

## 6. Seguridad y resiliencia

Esta unidad es documental y de solo lectura: no ejecuta proveedores, workers, bases del usuario ni tests de código. Las WUs futuras tocan `shared/domain`, `shared/platform/storage`, `orchestration`, `pdd`, `project`, `chat` y adaptadores SQLite/FS.

- **Destructive Testing Plan:** solo lectura en esta unidad. Las WUs usarán `t.TempDir()` y árboles efímeros; nunca la base, los Jobs, los worktrees ni los procesos reales del usuario. Probar: un slug con `..` o absoluto no escribe fuera de la raíz; un symlink de directorio o archivo se rechaza; los mismos bytes devuelven la misma referencia y bytes distintos otra; leer un artefacto corrupto devuelve `ErrArtifactCorrupt`; una referencia ausente devuelve `ErrArtifactNotFound`; un dueño desconocido no cae a una ruta; un Job/Step legacy conserva su hash y se marca legacy; un step nuevo tiene `PromptHash` = `prompt_hash`; un corte declara bytes guardados y hash de la fuente; la poda con referencias vivas se niega o las reporta; la poda sin `--apply` no borra. Cada recurso se limpia incluso al fallar.
- Los permisos de contenido potencialmente sensible son `0600`/`0700`; un artefacto público lo declara.
- La referencia no autoriza: el permiso lo comprueba el dueño (ADR 0032/0040).
- Sin secretos nuevos: las referencias llevan ids, hashes, tamaños y tipos, nunca prompts ni salidas.
- Sin MCP nuevo y sin cierre automático de issues.

## 7. Archivos afectados

Este PR documental:

- `docs/architecture/artifacts-references-a44.md`
- `docs/decisions/0047-artifact-identity-and-references.md`
- `pdd/tasks/artifacts-references-a44.md`
- `pdd/progress/artifacts-references-a44.md`

WUs futuras: `internal/shared/domain/` (tipo de referencia), `internal/shared/platform/storage/` (confinamiento y store), `internal/orchestration/domain/` (`receipt.go`, `lineage.go`, `artifact.go`), `internal/orchestration/app/run_flow/` (`service.go`, `run_delegated.go`, `step_record.go`, `previous_output.go`, `variables.go`, `context_package.go`), `internal/orchestration/adapters/artifacts/`, `internal/orchestration/adapters/fs/`, `internal/pdd/` (`app/board`, `adapters/sqlite`, `adapters/cli`), `internal/project/adapters/sqlite/`, `internal/chat/`, `cmd/pandorx/` (`worker_cmd.go`, `pdd_cmd.go`, `task_cmd.go`, `job_prune.go`, `trace_cmd.go`) y pruebas/fixtures.

## 8. Unidades propuestas

### WU1 - Contrato de referencia y resolución con origen validado (A44.3)
- **Base:** `develop`. **Alcance:** S1, S2, S4, S7, S9.
- **Diseño:** tipo `pandorx.artifact_ref/v1` en `shared/domain` (dueño, hash `sha256:<hex>`, media type, tamaño, fecha; sin ruta). Puerto `Resolver` por dueño con registro de owners y errores tipados. Helper de confinamiento en `shared/platform/storage`: `filepath.IsLocal`, comprobación por componente con `Lstat`, rechazo de symlinks/reparse points y apertura sin seguimiento donde la plataforma lo permita. No migra stores todavía.
- **Pruebas:** roundtrip JSON; dueño desconocido; hash inválido; `..`, absoluta y symlink de archivo/directorio rechazados; referencia ausente y corrupta tipadas; ningún error devuelve contenido vacío con éxito.
- **Archivos y estimación:** `internal/shared/domain/`, `internal/shared/platform/storage/`, pruebas; 350-450 líneas.

### WU2 - Almacén inmutable direccionado por contenido (A44.4)
- **Base:** WU1. **Alcance:** S3, S4, S7, S9.
- **Diseño:** store FS content-addressed por dueño: escritura a temporal en el mismo directorio, verificación del hash, `fsync` y rename; lectura verifica el hash antes de devolver; escritura idempotente sin API de update; `0600/0700`. Migrar primero los artefactos de ejecución: salidas materializadas y tickets (`delegate_materializer_fs.go`), el parche del worktree como artefacto con la rama como puntero registrado (`worktree.go:399-437`) y la salida de etapa de `report.Save`. `pdd/` conserva los documentos vivos.
- **Pruebas:** mismos bytes misma referencia; bytes distintos referencia distinta; releer verifica; archivo corrupto tipado; symlink fuera de raíz rechazado; modo `0600`; dos escritores concurrentes no se pisan.
- **Archivos y estimación:** store nuevo, `orchestration/adapters/fs/`, `orchestration/adapters/artifacts/`, `orchestration/app/run_flow/worktree.go`, pruebas; 500-600 líneas.

### WU3 - Procedencia del step y `PromptHash` veraz (A44.5)
- **Base:** WU2. **Alcance:** S5, S6, S9.
- **Diseño:** persistir el manifiesto de contexto como artefacto y enlazarlo desde `StepRecord` con campos aditivos (`package_ref`, `package_id`, `prompt_hash`); la preimagen del sello los incluye solo cuando existen, preservando identidades viejas. `PromptHash` pasa a ser el `prompt_hash` del paquete en todo step nuevo. Actualizar el probe que hoy fija lo contrario (`render_by_reference_probe_test.go:198-235`).
- **Pruebas:** step viejo conserva hash e identidad; step nuevo verifica y `PromptHash` = `prompt_hash`; manifiesto ausente es error tipado; no se guarda contenido de bloques.
- **Archivos y estimación:** `orchestration/domain/{receipt.go,lineage.go}`, `run_flow/{step_record.go,context_package.go,service.go,run_delegated.go}`, `adapters/sqlite/`, pruebas; 350-450 líneas.

### WU4 - Payload acotado por referencia (A44.6)
- **Base:** WU3. **Alcance:** S1, S2, S5, S6, S7.
- **Diseño:** `StepRecord.Output` y `delegation_jobs.output` ganan `output_ref` + resumen acotado; el baseline de revisión (`ReviewWorkspace.Baseline`) pasa a referencia. Lectores prefieren la referencia, caen al inline legado y lo marcan. Un preview declara `truncated`, `stored_bytes` y hash de la fuente completa. No se borra el campo legado.
- **Pruebas:** legacy con hash intacto; nuevo lee por referencia; referencia rota tipada y no vacía; corte declarado; el payload del Job baja de tamaño con la misma salida; el sello del step nuevo cubre los campos añadidos.
- **Archivos y estimación:** `orchestration/domain/`, `run_flow/`, `project/adapters/sqlite/`, `cmd/pandorx/worker_cmd.go`, pruebas; 500-600 líneas.

### WU5 - Retención explícita y poda de artefactos (A44.7)
- **Base:** WU4. **Alcance:** S8, S9.
- **Diseño:** clase de retención por store y comando `pandorx artifact prune --owner ... --before ... [--apply] [--json]` con dry-run por defecto. Protege contenido con referencias vivas; `--force` imprime qué referencias rompe. Documenta que `job prune` y `trace prune` no cambian, y que `.pandorx/{outputs,tickets,worktrees}`, logs, lineages y steps hoy no tienen poda.
- **Pruebas:** dry-run no borra; `--apply` borra solo lo anterior al corte; un artefacto referenciado se protege; `--force` reporta las referencias rotas; un artefacto ya ausente no es error; dos podas concurrentes son idempotentes.
- **Archivos y estimación:** `cmd/pandorx/` (comando nuevo), `shared/domain/`, `shared/platform/storage/`, adaptadores de dueño, pruebas; 350-500 líneas.

### A44.8 - Superficie de artefactos de Studio (U08b) - condicionada
- **No es WU de esta cadena.** Depende de A46.1 (#80) y de la decisión de destino de Studio (#61). El DTO de Studio solo transporta referencias; el contenido se pide al dueño con permiso. `task_status.Artifacts` deja de ser un preview cuando exista la referencia (WU1).

## 9. Orden, dependencias y entrega

WU1 -> WU2 -> WU3/WU4 -> WU5, en Stacked PRs. WU3 y WU4 pueden ir en paralelo después de WU2 si no comparten archivos. Cada WU se mide contra su base inmediata con `pdd pr-size` y no supera 600 líneas. Total estimado: 2,050-2,600 líneas con pruebas. Esta entrega documental es un solo commit, sin push, PR ni cierre.

## 10. Riesgos

- **R1 - Hash de bytes no canónicos.** `report.Save` estampa la fecha; se hashea lo escrito, no una representación con reloj.
- **R2 - Referencia rota silenciosa.** Errores tipados y prohibición de `("", nil)`.
- **R3 - Poda que borra lo referenciado.** Dry-run por defecto y protección de referencias vivas.
- **R4 - Symlink/TOCTOU.** Confinamiento por componente y pruebas con recursos temporales.
- **R5 - Doble almacenamiento.** La deduplicación por hash es la identidad; la retención considera todas las referencias.
- **R6 - Duplicar A42/A46.** ADR 0047 fija la frontera: A44 referencia, A42 manifiesta, A46 transporta.
- **R7 - Número de ADR ocupado.** 0047 está libre; si otra rama lo toma, se renumera al integrar.
- **R8 - Deriva al trabajo visual.** A44.8 no entra en esta cadena.

## 11. Decisiones propuestas para aprobación humana

- **D1:** Aprobar el ADR 0047 como contrato de identidad, referencia y retención de artefactos.
- **D2:** Aceptar A44.1 como entregada y descomponer A44.2 en WU1-WU5.
- **D3:** No extender el `ArtifactRef` del tablero; crear un tipo durable nuevo.
- **D4:** Implementar WU1 antes de WU2; WU5 al final, cuando existan referencias que proteger.
- **D5:** Mantener A44.8 condicionada y no cerrar #78 ni issues relacionados automáticamente.

## 12. Estado final y verificación (este PR)

| Check | Requerido | Comando | Estado |
|---|---|---:|---|
| Validación del plan | Sí | `go run ./cmd/pandorx pdd validate plan pdd/progress/artifacts-references-a44.md` (también `--strict`) | passed |
| Whitespace y alcance del worktree | Sí | `git diff --cached --check`; `git status --short --branch` | 4 archivos previstos |
| Tamaño del commit | Sí | `go run ./cmd/pandorx pdd pr-size --base origin/develop --head HEAD` | passed (`+421 -0`, 421/600) |

## 13. Mapa criterio de aceptación de la épica -> prueba

| Criterio | Prueba / evidencia | WU |
|---|---|---|
| A44.1: contratos, identidad, permisos y retención; decide `ArtifactRef` | §1-§4 de la auditoría; ADR 0047 D1-D3 | Entregada |
| A44.2: ruta relativa no escapa; persistencia y lectura verifican identidad y hash | Pruebas de confinamiento (WU1) y de hash en lectura (WU2) | WU1, WU2 |
| Épica: decisiones aplicables y alternativas con ADR | ADR 0047; §3 de la auditoría | Documental |
| Épica: unidades resueltas o descartadas justificadamente | §4 de la auditoría; §8 de este plan | Documental |
| Épica: compatibilidad y gobernanza, sin cierre automático | §6 de este plan; D5 | Documental |
| S6: `PromptHash` completo | `TestTheProbeRenderByReferenceSealBindsTheReference` actualizado + prueba nueva | WU3 |
| S5/S8: payload y retención | Pruebas de WU4 y WU5 | WU4, WU5 |
| Studio U08b: referencias y permisos | DTO de A46.1; sin UI en esta cadena | A44.8 |
