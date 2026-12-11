# Task: Caracterizar transiciones reales del job (A07)

Slug: characterize-job-transitions-a07
Status: active
Date: 2026-12-11

## Context

Caracterizar transiciones reales del job (A07)

## Specs

S1. Inventario actual contra develop: Contrastar estados, escritores, operaciones y predicados SQL de jobs con el código actual, la política pura de transiciones y los callers humanos/administrativos. Incluir enqueue, claim y recuperación, complete/fail/skip, pausas, respuesta humana, checkpoint hijo, resolución suspendida, expiración y heartbeat.
S2. Matriz verificable de transiciones: Consolidar una tabla de origen/destino, operación y actor, condición de lease/autorización, carácter terminal, evento durable y pruebas existentes. Diferenciar cambio de estado, renovación de lease y resolución que conserva estado.
S3. Discrepancias, límites y evidencia: Registrar discrepancias reales entre documentación, implementación y pruebas, o declarar que no se encontraron. Citar archivos/tests/comandos ya ejecutados con resultados disponibles; no volver a ejecutar pruebas destructivas sobre datos reales ni afirmar garantías fuera de la evidencia.
S4. Caracterizar checkpoints hijos: Añadir pruebas SQLite dirigidas bajo `t.TempDir` para `DecideChildBatch`, `CheckChildBatchDecision` y `ResumeInputCheckpoint`: decisión ligada a la propuesta vigente; rechazo de batch/decisión inexistente o incompatible; reanudación solo del checkpoint coincidente; actualización a `queued` y evento durable atómico tras una respuesta válida; rechazo sin mutación cuando la propuesta cambió.

## Tasks

- [x] T1: Contrastar la matriz existente contra código y callers actuales
- [x] T2: Documentar evidencia, discrepancias y límites sin duplicar tests existentes
- [x] T3: Caracterizar decisiones y reanudaciones de checkpoint hijo con SQLite temporal

## Log

- L1: Task scaffolded for slug "characterize-job-transitions-a07": Caracterizar transiciones reales del job (A07).
- L2: Se verificó la base inmediata `f8ace68` y se consolidó la matriz con los writers, política de dominio, callers y journal durable de #87.
- L3: Se añadieron cinco escenarios SQLite para decisiones/checkpoints hijos y se registró la evidencia dirigida en `pdd/review/characterize-job-transitions-a07.md`.
