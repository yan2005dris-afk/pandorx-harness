# Task: Definir el contrato entre eventos, actividad y logs (A22)

Slug: define-event-activity-log-contract-a22
Status: active
Date: 2026-12-13

## Context

La issue #48 pide precisar qué conserva el feed durable, qué expresa la actividad mostrada al seguir un Job y qué son los logs, sin prometer replay que el cursor actual no ofrece. A18 auditó el feed y A20 fijó la consulta individual paginada. El plan debe revalidar ambas cosas contra `develop` antes de cerrar el contrato.

## Specs

S1. Clasificar eventos durables, snapshots/actividad de seguimiento y logs o spans con sus productores, almacenes, consumidores y payloads.
S2. Documentar el alcance y recuperación del cursor: feed compartido, filtrado por Job/grupo, orden, semántica de `after`, paginación y retención observada en `develop`.
S3. Explicar qué se puede agrupar en `job wait --group` y qué información se recupera del feed, del estado actual o de otro almacén.
S4. Dejar explícito que un cursor de eventos de estado no es cursor ni garantía de replay de logs/actividad; no insinuar que reconectar repone salida de agente.
S5. Añadir una prueba de contrato que evite confundir el feed durable con contenido/logs, reutilizando interfaces y pruebas actuales.
S6. No crear un segundo journal, nueva retención, schema ni cambios de producción. Si la evidencia exige alguno, detenerse y solicitar aprobación del alcance actualizado.

## Tasks

- [ ] T1: Revalidar productores, almacenes, consumidores y política efectiva en `develop`.
- [ ] T2: Especificar eventos vs. actividad vs. logs, incluidos agrupación, cursores y recuperación.
- [ ] T3: Añadir la prueba de contrato mínima y documentación.
- [ ] T4: Registrar evidencia, limitaciones y tamaño final en el PDD.

## Log

- L1: Scaffold creado desde la issue #48 después de cerrar A18 (#44), A20 (#46) y A21 (#47).
- L2: Memoria consultada: ejecuciones A18/A19/A20; se trataron como antecedentes, no como sustituto de inspeccionar `develop`.
