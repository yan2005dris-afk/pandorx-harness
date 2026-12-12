# Task: [A16] Implementar cancelación individual para un executor soportado

Slug: cancel-job-a16
Status: active
Date: 2026-12-12

## Context

Issue #42 depende de A15 (#41), integrada en PR #108. A15 distingue aceptación durable de confirmación de parada y documenta límites de los procesos locales por plataforma. El worker ya propaga `context.Context`; `cliexec.Run` mata el grupo privado en Unix y el proceso hijo directo en Windows. Falta una solicitud durable entre el CLI `pandorx job` y un worker activo.

La base es `develop` tras el merge A15 `9bc68273bbfee731854aac36d78f60ef5d4a9abb`; la rama nueva es `feat/cancel-job-a16`. Implementar una sola cancelación individual para el executor `cliexec`. No incluye grupos/hijos ni invocaciones remotas.

## Specs

- **S1 — Estados:** `queued → cancelled`; `running → cancelling → cancelled`. Rechazar estados no cancelables. `cancelling` no es claimable.
- **S2 — CAS/eventos:** petición y confirmación con el mismo Attempt/fencing token, eventos atómicos, repetición idempotente y competencia segura con Claim, Complete, Fail y Heartbeat.
- **S3 — Ejecución:** Heartbeat detecta la petición tipada, cancela contexto; worker espera el resultado del executor y no registra `cancelled` antes de confirmación local. No convertirlo en fallo genérico.
- **S4 — CLI/evidencia:** `pandorx job cancel <job_id>` comunica claramente aceptación, parada, repetición y rechazo; preserva logs, linaje y worktree existentes sin prometer rollback remoto.
- **S5 — Pruebas:** SQLite temporal y dos conexiones para CAS/carreras; procesos hijos controlados para garantías Unix y límite Windows de proceso directo/WaitDelay.

## Tasks

- [ ] T1: Revisar A15/A07, transiciones y journaling para concretar actores, causas y CAS de cancelación.
- [ ] T2: Implementar estados, transición y operaciones request/confirm en servicio y SQLite.
- [ ] T3: Conectar la señal del heartbeat al contexto de `executeJob` y al executor `cliexec`.
- [ ] T4: Añadir el comando CLI individual y sus respuestas para estados/repeticiones.
- [ ] T5: Añadir pruebas temporales de repositorio, worker, CLI y procesos gestionados Unix/Windows.
- [ ] T6: Documentar límites de crash/descendientes desacoplados y registrar evidencia/diff-size.

## Log

- L1: Issue #42 verificada abierta; #41 está cerrada por PR #108.
- L2: Memoria consultada: JOB-06 y JOB-08 permanecen como propuestas; no se interpretan como decisiones aprobadas para esta tarea.
- L3: `develop` actualizado con el merge A15; base `9bc68273bbfee731854aac36d78f60ef5d4a9abb`.
- L4: Rama nueva `feat/cancel-job-a16` creada desde `develop`.
- L5: PDD preparado; no se modificó código de producción.
- L6: Plan aprobado por el usuario; modo de ejecución elegido: Pandorx.
- L7: El usuario aprobó replanificar A16 en dos PRs apilados tras medir 693 líneas en el diff completo.
