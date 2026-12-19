# Task: [A44] Artefactos y referencias: auditoría y unidades restantes

Slug: artifacts-references-a44
Status: proposed
Date: 2026-12-19
Epic: [#78](https://github.com/yan2005dris-afk/pandorx-harness/issues/78)

## Context

A44 pide seguir la evolución de artefactos y referencias contrastando primero lo existente. La auditoría confirma que las salidas se guardan completas y sin tope en tres lugares (lineage, `step_records` y la fila del Job), que no existe una referencia durable con origen validado y que el manifiesto de contexto se construye pero se descarta. También confirma que la retención solo cubre Jobs, spans y worktrees. El ADR 0047 fija identidad por contenido, referencia opaca resuelta por el dueño, inmutabilidad, retención explícita, errores tipados y validación de origen. Esta unidad no implementa código de producción.

## Specs

S1. Una referencia de artefacto es un valor versionado (`pandorx.artifact_ref/v1`) con dueño, hash, media type, tamaño y fecha; nunca ruta ni contenido.
S2. El contenido lo resuelve el dueño del store; sostener una referencia no autoriza y un dueño desconocido es un error tipado.
S3. La identidad es SHA-256 de los bytes exactos; escribir lo mismo devuelve la misma referencia y no hay actualización ni sobrescritura.
S4. El origen se valida contra la raíz del store: sin `..`, rutas absolutas ni symlinks/reparse points que escapen; permisos mínimos.
S5. El payload de Job/Step lleva resumen acotado y referencia; el lector prefiere la referencia, cae al inline legado marcándolo y un corte se declara.
S6. `StepRecord.PromptHash` es el `prompt_hash` del paquete de contexto en todo step nuevo; el manifiesto se persiste por referencia.
S7. Una referencia rota es un error tipado (no encontrado, corrupto, dueño desconocido, retención rechazada), nunca vacío.
S8. La retención se declara por store; la poda es explícita, con dry-run por defecto y respeta referencias vivas.
S9. Los esquemas son aditivos; el DTO de Studio transporta referencias (A46.1); sin MCP nuevo y sin cierre automático de issues.

## Out of scope

- Implementar las WUs: este work item solo entrega auditoría, ADR, ticket y plan.
- Redacción, cifrado o borrado de contenido por privacidad (unidad de A37).
- Re-decidir autoridad de tareas (ADR 0033), manifiesto de contexto (A42), presupuestos (A43) o DTO Task/Run/conversación (A46).
- Implementar la UI de Studio (U08a/U08b) ni decidir su destino tecnológico.
- Crear issues individuales o cerrar la épica #78.

## Acceptance criteria

- [ ] Auditoría con citas archivo:línea: creación, referencia, recuperación y expiración de cada artefacto, con seguridad de referencia y Studio.
- [ ] A44.1 entregada y A44.2 descompuesta; unidades necesarias, condicionadas y descartadas con justificación.
- [ ] ADR 0047 con decisiones irreversibles y alternativas, sin re-decidir ADR 0016/0030/0033/0034/0045/0046.
- [ ] Plan con secciones canónicas 1-7 en orden, WUs de 600 líneas o menos, validado con `pdd validate plan` y medido con `pdd pr-size`.
- [ ] Sin cambios de producción, push, PR ni cierre de issues.

## Evidence

- Auditoría y disposición: `docs/architecture/artifacts-references-a44.md`.
- Contrato y plan: `docs/decisions/0047-artifact-identity-and-references.md`, `pdd/progress/artifacts-references-a44.md`.
- Base: `origin/develop` `be83e74`.

## Tasks

- [x] T1 (WU1): contrato de referencia y resolución con origen validado.
- [x] T2 (WU2): almacén inmutable direccionado por contenido.
- [x] T3 (WU3): procedencia del step y `PromptHash` veraz.
- [x] T4 (WU4): payload acotado por referencia.
- [x] T5 (WU5): retención explícita y poda de artefactos.
- [ ] T6 (A44.8): superficie de artefactos de Studio, condicionada a A46.1 y al destino de Studio.

## Log

- L1 (2026-12-19): auditoría documental en `feat/a44-artifacts-audit` sobre `origin/develop` `be83e74`: A44.1 entregada, A44.2 descompuesta en WU1-WU5, A44.8 condicionada, ADR 0047 y plan. Sin código de producción, push ni PR.
- L2 (2026-12-19): WU1 implementada en `feat/a44-artifact-ref-wu1`: `ArtifactRef` opaco `pandorx.artifact_ref/v1`, registro de resolvers por dueño con errores tipados y confinamiento de origen (`LocalPath`, `ConfinedPath`, `OpenConfined`). Pruebas con `-race`.
- L3 (2026-12-19): WU2 implementada en `feat/a44-content-store-wu2`: `ArtifactStore` inmutable direccionado por SHA-256 con publicación atómica (temporal exclusivo + fsync + link sin overwrite), lectura verificada, permisos `0600/0700` y registro como resolver del dueño; el materializer de `delegate` consume el store para salidas y tickets. Pruebas con `-race`.
- L4 (2026-12-19): WU3 implementada en `feat/a44-prompt-hash-wu3` (apilada sobre WU2): `StepRecord.PromptHash` es el hash del prompt enviado (el `prompt_hash` del manifiesto cuando existe), con `package_id`/`package_ref` aditivos que el sello incluye solo cuando existen; el manifiesto se persiste por referencia en el store del dueño `context` junto a la base de lineage y se lee con errores tipados (`ErrContextManifestMissing`, `ErrArtifactNotFound`, `ErrArtifactCorrupt`). Los registros históricos conservan su hash e identidad. Pruebas con `-race`.
- L5 (2026-12-19): WU4 implementada en `feat/a44-bounded-payload-wu4` (apilada sobre WU3): el payload de `lineages`/`step_records` acota las salidas grandes a un preview declarado (`truncated`, `stored_bytes`, `source_bytes`, `source_hash`) con `output_ref` al store del dueño `lineage`, el baseline de revisión se guarda por referencia, y `delegation_jobs.output` se acota con un marcador que apunta al step. La lectura hidrata la referencia y las filas históricas conservan su salida completa. Sin DDL. Pruebas con `-race`.
- L6 (2026-12-19): WU5 implementada en `feat/a44-retention-wu5` (apilada sobre WU4): `pandorx artifact prune --owner <store> --before <RFC3339> [--apply] [--json] [--force]` con dry-run por defecto y `ArtifactRetention` (durable/prunable/ephemeral) declarada por store en la composición; la poda indexa las referencias vivas de `lineages`/`step_records` (salida, baseline y manifiesto) y protege su contenido, `--force` imprime cada referencia que rompe y es obligatorio para un store durable, un objeto ausente no es error y repetir la poda es idempotente. Si un artefacto referenciado falta al leer se mantiene el error duro tipado (`ErrArtifactNotFound`), sin degradar al preview de WU4 (ADR 0047 D6). `job prune`/`trace prune` conservan su alcance; `.pandorx/{outputs,tickets,worktrees}`, logs, lineages y steps siguen sin poda. Sin DDL. Pruebas con `-race`.
