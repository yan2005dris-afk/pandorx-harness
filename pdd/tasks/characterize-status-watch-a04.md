# Task: Caracterizar status watch y espera de grupos (A04)

Slug: characterize-status-watch-a04
Status: active
Date: 2026-12-11

## Context

Caracterizar status watch y espera de grupos (A04)

## Specs

S1. Caracterizar checkpoints, desconexión y heartbeat en status --watch: Añadir pruebas que documenten que status --watch emite solo cambios, termina limpiamente ante needs_input y awaiting_review_approval, respeta cancelación/desconexión e informa pérdida de heartbeat; cubrir el recheck periódico sin escrituras.
S2. Caracterizar cursor y terminación de job wait --group: Añadir pruebas aisladas con DB temporal que verifiquen cursor/eventos, retorno al requerir atención, finalización del grupo y cancelación, preservando el contrato actual.
S3. Caracterizar disponibilidad y fallo de fsnotify por comando: Probar la conducta actual ante fallo de creación/registro de watcher: status --watch conserva el polling periódico; job wait --group devuelve el error actual. Mantener ambos comportamientos y documentar la diferencia sin unificarlos.
S4. Registrar evidencia verificable de A04: Actualizar el documento PDD con comandos, resultados, rutas y limitaciones comprobadas para la implementación y revisión.

## Tasks

- [ ] T1: Inspeccionar contratos y diseñar seams de watcher mínimos
- [ ] T2: Caracterizar checkpoints, cancelación y heartbeat de status-watch
- [ ] T3: Caracterizar cursor, atención, finalización y cancelación de group-wait
- [ ] T4: Inyectar fallos fsnotify en pruebas sin cambiar comportamiento de producción
- [ ] T5: Ejecutar pruebas dirigidas y registrar evidencia PDD

## Log

- L1: Task scaffolded for slug "characterize-status-watch-a04": Caracterizar status watch y espera de grupos (A04).
