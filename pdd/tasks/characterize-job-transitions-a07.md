# Task: Caracterizar transiciones reales del job (A07)

Slug: characterize-job-transitions-a07
Status: active
Date: 2026-12-11

## Context

Caracterizar transiciones reales del job (A07)

## Specs

S1. Inventario actual contra develop: Contrastar estados, escritores, operaciones y predicados SQL de jobs con el código actual, la política pura de transiciones y los callers humanos/administrativos. Incluir enqueue, claim y recuperación, complete/fail/skip, pausas, respuesta humana, checkpoint hijo, resolución suspendida, expiración y heartbeat.
S2. Matriz verificable de transiciones: Consolidar una tabla de origen/destino, operación y actor, condición de lease/autorización, carácter terminal, evento durable y pruebas existentes. Diferenciar cambio de estado, renovación de lease y resolución que conserva estado.
S3. Discrepancias, límites y evidencia: Registrar discrepancias reales entre documentación, implementación y pruebas, o declarar que no se encontraron. Citar archivos/tests/comandos ya ejecutados con resultados disponibles; no afirmar garantías fuera de la evidencia.
S4. Caracterizar checkpoints hijos: Añadir pruebas SQLite dirigidas para DecideChildBatch, CheckChildBatchDecision y ResumeInputCheckpoint: decisión ligada a la propuesta vigente; rechazo de batch/decisión inexistente o incompatible; reanudación solo del checkpoint coincidente; actualización a queued y evento durable atómico tras una respuesta válida; rechazo sin mutación cuando la propuesta cambió. No cambiar código de producción.

## Tasks

- [ ] T1: Contrastar la matriz existente contra código y callers actuales
- [ ] T2: Documentar evidencia, discrepancias y límites sin duplicar tests existentes
- [ ] T3: Añadir pruebas dirigidas del checkpoint hijo con SQLite efímera

Los documentos vivos `pdd/progress/characterize-job-transitions-a07.md` y `pdd/review/characterize-job-transitions-a07.md` son dos ubicaciones del mismo artefacto según su etapa; ambos quedan dentro del alcance declarado.

## Log

- L1: Task scaffolded for slug "characterize-job-transitions-a07": Caracterizar transiciones reales del job (A07).
