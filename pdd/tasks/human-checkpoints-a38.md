# Task: [A38] Respuestas y checkpoints humanos: identidad y respuesta idempotente

Slug: human-checkpoints-a38
Status: proposed
Date: 2026-12-18
Epic: [#72](https://github.com/yan2005dris-afk/pandorx-harness/issues/72)

## Context

A38 pide caracterizar las respuestas y checkpoints humanos (A38.1) y aplicar una
respuesta formal idempotente (A38.2), sin duplicar A35 (aprobaciones versionadas)
ni A37 (conversaciones). La auditoría
(`docs/architecture/human-checkpoints-a38.md`) confirma que la pausa es durable y
la pregunta tipada, pero que cuatro superficies responden por dos caminos
distintos: dos no ligan la respuesta a su pregunta, ninguna guarda un command ID,
dos registran una persona como `child_checkpoint` y no se guarda quién respondió.
El contrato está en el ADR 0042. Esta unidad no implementa código de producción.

## Specs

S1. Una ruta de respuesta para CLI, watch, IPC y herramienta; el lote de hijos conserva su actor y ledger.
S2. Identidad de checkpoint `(job_id, step_id, hash de la pregunta tipada)`, fijada al pausar y nunca editada.
S3. La respuesta se liga a esa identidad; un checkpoint que no coincide es conflicto tipado sin mutación.
S4. `command_id` provisto o derivado; misma clave no reanuda dos veces y otra clave es conflicto.
S5. Se registra autor (cuenta OS y superficie), fecha y digest; el texto no va al journal.
S6. La reanudación no repite pasos sellados ni aprobaciones aplicadas y no encola dos runs.
S7. Migración aditiva v20 -> v21 verificada sobre base previa; Jobs pausados viejos siguen respondibles.
S8. Dos respuestas concurrentes: un solo ganador.
S9. Sin MCP nuevo y sin cierre automático de issues; #72 sigue abierta.
S10. Entrega documental validada; sin push, PR ni cierre de issues.

## Out of scope

- Implementar las WUs: este work item solo entrega documentos.
- Redefinir el ledger de aprobaciones de A35 o añadir identidad de quien aprueba.
- La superficie TUI del checkpoint del worker (A38.3 propuesta).
- Propiedad de sesiones (A45), DTO de Studio (A46), retención del contenido.
- Crear issues individuales o cerrar la épica #72.

## Acceptance criteria

- [ ] Auditoría con citas archivo:línea que distingue comentario, respuesta, aprobación y reanudación sin duplicar A35/A37.
- [ ] A38.1 satisfecha y A38.2 confirmada; unidades clasificadas como necesarias, diferidas o descartadas.
- [ ] ADR 0042 con identidad de checkpoint, command ID, atribución, reanudación y separación de aprobaciones.
- [ ] Plan con secciones 1-7 canónicas, WUs ≤600 líneas y estimación total.
- [ ] Plan validado con `pdd validate plan` y cambio medido con `pdd pr-size`.
- [ ] Sin cambios de producción, push, PR ni cierre de issues.

## Evidence

- Auditoría y ADR: `docs/architecture/human-checkpoints-a38.md`,
  `docs/decisions/0042-human-checkpoint-answers.md`.
- Plan y evidencia: `pdd/progress/human-checkpoints-a38.md`.

## Tasks

- [x] T1 (WU1): una sola respuesta, ligada al checkpoint y atribuida (S1, S2, S3, S5).
- [x] T2 (WU2): command ID e idempotencia con migración v21 (S4, S7, S8).
- [x] T3 (WU3): verificación de compatibilidad, informe y documentación (S6, S7, S9).

## Log

- L1 (2026-12-18): unidad documental en `feat/a38-human-checkpoints-audit` sobre
  `origin/develop` `a711ff5`: auditoría A38.1, ADR 0042 y plan con tres WUs. Sin
  código de producción, push ni PR.
- L2 (2026-12-18): WU1 en `feat/a38-answer-command-wu1`: una única respuesta humana ligada a `(job, step, pregunta tipada)`, actor `human/human_answer` con `answered_by` y superficie en el detalle del evento sin el texto, checkpoint obsoleto como conflicto tipado, las cuatro superficies convergen y el lote de hijos conserva `child_checkpoint`; sin DDL.
- L3 (2026-12-18): WU2 en `feat/a38-answer-command-wu2`: `command_id` durable por respuesta (`--command-id`, `request_id` en stdio/broker, clave del servicio `delegate` o derivada del checkpoint y el digest), CAS sobre `checkpoint_id` y `answer_command_id`, replay `already_answered` frente a conflicto tipado, un solo ganador concurrente y migración aditiva v20 -> v21 con `checkpoint_id`, `answer_command_id`, `answered_by` y `answered_at`; `ResumeWithAnswer` pasa por el camino nuevo.
- L4 (2026-12-18): WU3 en `feat/a38-checkpoint-verification-wu3`, apilada sobre WU2: prueba de compatibilidad con fixture de workspace v20 real (lectura read-only sin migrar, pausa, orden y datos conservados, identidad derivada al responder y replay sin segundo evento), R9 de solo lectura en `pdd doctor` (pausa sin identidad o con identidad inconsistente, respuesta a medias y journal con actor/comando distinto) y documentación con el mapa criterio de la épica -> prueba.
