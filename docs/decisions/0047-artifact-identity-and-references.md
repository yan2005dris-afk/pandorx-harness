# ADR 0047: Identidad, referencia y retención de artefactos de ejecución

- **Status:** Proposed (para aprobación humana; sin implementación)
- **Date:** 2026-12-19
- **Deciders:** Pandorx project owner
- **Work item:** `artifacts-references-a44` (A44, épica #78)
- **Related:** [ADR 0016](0016-pdd-plan-driven-development.md) (árbol PDD), [ADR 0030](0030-pdd-kanban-canonical-columns.md) (columnas canónicas), [ADR 0033](0033-task-revision-and-authority.md) (revisión y autoridad), [ADR 0034](0034-context-package-manifest.md) (manifiesto de contexto), [ADR 0045](0045-context-reproducibility.md) (reproducibilidad), [ADR 0040](0040-execution-run-authorization.md) (ExecutionRun), auditoría [A44](artifacts-references-a44.md)

---

## Contexto

Las ejecuciones producen artefactos que hoy se guardan como contenido, no como referencias:

- La salida de cada step vive completa en `StepRecord.Output` y en el payload del lineage (`internal/orchestration/domain/receipt.go:87-131`; `internal/orchestration/adapters/sqlite/lineage_store_sqlite.go:37-125`), y otra copia entera en `delegation_jobs.output` (`internal/shared/platform/sqlite/schema_workspace.go:139-188`).
- No hay un tipo de referencia durable: `PreviousOutputRef` es texto para el prompt (`internal/orchestration/app/run_flow/previous_output.go:18-52`), `ArtifactRef` es una proyección de rutas del tablero (`internal/orchestration/domain/artifact.go:79-90`) y `task_status.Artifacts` es la salida truncada a 80 bytes (`internal/orchestration/adapters/delegation/task_status.go:357-374`).
- Varios adapters unen un nombre a una raíz sin comprobar que no escape: `SaveKanbanCard`, `MoveKanbanCard` y `AddArchiveWorkItem` (`internal/orchestration/adapters/artifacts/store.go:551-668`), `MaterializeTicket` (`internal/orchestration/adapters/fs/delegate_materializer_fs.go:27-44`) y `export-pdd` (`internal/pdd/app/board/board.go:229-315`).
- El manifiesto de contexto se construye pero no se persiste, y `PromptHash` sigue siendo el hash de la entrada (`internal/orchestration/app/run_flow/step_record.go:53`); el ADR 0034 §9 asigna ese requisito a A44 (`docs/decisions/0034-context-package-manifest.md:290`).
- La poda es parcial: `job prune` borra Jobs, intentos y eventos pero no lineages, steps, logs, parches ni salidas (`cmd/pandorx/job_prune.go:14-62`; `internal/project/adapters/sqlite/delegate_job_prune_repository_sqlite.go:19-98`), y `trace prune` solo borra spans (`cmd/pandorx/trace_cmd.go:149-180`).

## Decisión

### D1. Un artefacto es contenido inmutable; el documento vivo no es un artefacto

Un artefacto es una secuencia de bytes producida por una ejecución y direccionada por contenido. Los documentos vivos de PDD (`pdd/<columna>/<slug>.md`), la especificación `pdd/tasks/<slug>.md` y las vistas materializadas de memoria del proyecto (KDD) no son artefactos de este ADR: siguen su contrato de revisión y autoridad (ADR 0030/0033) y pueden reescribirse. Los informes de etapa que capturan la salida de una ejecución (`pdd/active/<slug>/{plan,apply,review}.md`) sí son artefactos: son copias de salidas, no el documento vivo. Si un documento vivo se congela para una ejecución, la copia congelada también es un artefacto; `FrozenTask.PlanHash` es el precedente (`internal/pdd/domain/frozen.go:10-27`).

### D2. La referencia es opaca y la resuelve su dueño

La referencia es `pandorx.artifact_ref/v1`: esquema, `owner`, `hash`, `media_type`, `size` y `created_at`. No lleva ruta ni contenido. El consumidor pide el contenido al dueño del store (`owner.Resolve(ref)`); los dueños son stores registrados por la composición (lineage, reports, worktree, materializer, chat, spans, joblog). Sostener una referencia no autoriza nada: el dueño comprueba el permiso (ADR 0032/0040). Ningún DTO entrega una ruta del sistema de archivos.

### D3. La identidad es el hash de los bytes exactos

La identidad es SHA-256 sobre los bytes exactos, codificado `sha256:<hex>`. El almacén se direcciona por contenido: escribir los mismos bytes devuelve la misma referencia (idempotente) y bytes distintos producen una referencia nueva. No hay API de actualización ni de sobrescritura. Un `source_id` semántico puede viajar como procedencia, pero nunca es la clave de búsqueda. El algoritmo y la codificación están versionados por el esquema: cambiarlos es un esquema nuevo, no un cambio silencioso.

### D4. La retención es explícita y la poda respeta las referencias

Cada store declara su clase de retención (`durable`, `ephemeral`, `prunable`) y una operación de poda con dry-run por defecto, corte `--before` y `--apply`, como `job prune` y `trace prune`. La poda nunca borra contenido con una referencia viva: o se niega, o informa las referencias rotas; borrar contenido referenciado exige un `--force` explícito que imprime qué rompe. `job prune` y `trace prune` conservan su alcance actual y no se convierten en podas de artefactos. La redacción o el borrado de contenido sensible sigue siendo la unidad de privacidad que A37 difirió (`docs/architecture/chat-sessions-a37.md:377`).

### D5. El contenido grande no viaja en el payload; el corte se declara

Las filas de Job y Step llevan un resumen acotado y una referencia; el contenido completo vive en el store del dueño. Los lectores prefieren la referencia, caen al campo inline legado y marcan el registro como legacy. Un artefacto que guarda menos bytes que su fuente declara `truncated`, `stored_bytes` y el hash de la fuente completa: nunca se corta en silencio. `StepRecord.PromptHash` pasa a ser el `prompt_hash` del paquete de contexto (hash del prompt entero) en todo step nuevo, y el manifiesto se persiste por referencia. Los registros viejos conservan su valor y su identidad (ADR 0034 §9; ADR 0045).

### D6. Una referencia rota es un error tipado, nunca vacío

El resolver devuelve `(nil, error)`, nunca `("", nil)` ni una referencia cero. Los errores son `ErrArtifactNotFound` (envuelve `fs.ErrNotExist`), `ErrArtifactCorrupt` (hash distinto), `ErrArtifactOwnerUnknown` y `ErrArtifactRetentionRefused`.

### D7. El origen se valida y los permisos son mínimos

El store resuelve cada ruta contra su raíz con `filepath.IsLocal` y comprobación por componente; rechaza `..`, rutas absolutas y symlinks o reparse points que escapen de la raíz, y usa aperturas sin seguimiento cuando la plataforma lo permite. El contenido que puede llevar prompts o salidas se escribe `0600` en directorios `0700` (hoy el store de artefactos PDD escribe `0644/0755`: `internal/orchestration/adapters/artifacts/store.go:64-67`); un artefacto deliberadamente público lo declara. El store no redacta en silencio: el saneamiento pertenece al escritor (precedente: spans en `internal/orchestration/app/trace/spans.go:110-134`).

### D8. Frontera con Studio y gobernanza

El DTO de Studio lleva referencias y metadatos, nunca rutas ni contenido; el contenido se pide al dueño con permiso. A44 posee la semántica de la referencia, A46.1 el DTO versionado de lectura (issue #80), y el trabajo visual de Studio (U08b, #64) espera la decisión de destino de Studio. Los esquemas son aditivos y un lector v1 ignora campos que no conoce; no hay superficie MCP nueva; ningún código cierra issues automáticamente.

## Consecuencias

- Un artefacto se puede verificar (hash), deduplicar y retener por separado de la fila que lo produjo.
- Las referencias sobreviven a la poda del Job y a la rotación de logs; una referencia rota se ve como error, no como ausencia.
- La migración es incremental: los campos inline siguen legibles y cada lector declara cuándo cae al modo legacy.
- Deduplicar por contenido obliga a que la retención considere todas las referencias, no solo la última escritura.
- El store de artefactos PDD deja de ser el destino de las salidas de ejecución; `pdd/` conserva los documentos vivos.
- La redacción de secretos y el borrado por privacidad quedan fuera y siguen siendo deuda de A37.

## Alternativas consideradas

1. **Extender el `ArtifactRef` del tablero con hash y dueño.** Rechazada: es una proyección de rutas para la UI (`internal/orchestration/domain/artifact.go:79-90`), no una identidad durable; sobrecargarlo mezcla el tablero con el almacén.
2. **Un store central único para todos los artefactos.** Rechazada por ahora: cada contexto ya tiene su base y su ciclo de vida; una referencia con dueño permite centralizar después sin cambiar el contrato.
3. **Guardar el contenido en el payload y solo añadir un hash.** Rechazada: es el estado actual y es lo que infla las bases; el hash sin store no recupera nada.
4. **Borrar automáticamente lo que la poda del Job deje huérfano.** Rechazada: viola la retención explícita y puede borrar trabajo que un humano aún no leyó.
5. **Usar el hash de contenido como token de CAS del documento vivo.** Rechazada por ADR 0033 (alternativa 4): un documento vivo necesita revisión y autoridad, no identidad de contenido.
6. **Aceptar rutas en el DTO de Studio y confinar en el cliente.** Rechazada: el cliente no es la frontera de seguridad; el dueño del store es quien valida.

## Non-goals

No se re-deciden la autoridad de tareas (ADR 0033), el manifiesto de contexto (ADR 0034/0045), los presupuestos de ejecución (ADR 0046) ni los DTO Task/Run/conversación (A46.1). No se implementa redacción, cifrado ni borrado por privacidad. No se decide el destino tecnológico de Studio.
