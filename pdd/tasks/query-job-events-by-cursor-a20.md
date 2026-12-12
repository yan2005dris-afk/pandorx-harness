# Task: Establecer el contrato de consulta individual por cursor (A20)

Slug: query-job-events-by-cursor-a20
Status: active
Date: 2026-12-12

## Context

Caracterizar y probar la consulta individual paginada de eventos durables de Jobs. Reutilizar `delegation_group_events` y el comando `pandorx job events`; no introducir stream, segundo journal ni retención automática.

## Specs

S1. Caracterizar el contrato de consulta actual: verificar que `ListJobEvents` filtra por Job, usa cursor exclusivo ascendente y límite acotado; documentar que el cursor pertenece al feed global compartido y reutilizar el CLI existente.
S2. Garantizar paginación y reconexión sin duplicados: con SQLite temporal, leer páginas consecutivas, cerrar/reabrir la DB y reanudar desde el último cursor; comprobar orden, ausencia de duplicados y aislamiento por Job, conservando el JSON actual.
S3. Evitar transacciones abiertas al escribir al cliente: con un writer CLI controlado, demostrar que la consulta finalizó y cerró sus filas antes de emitir la respuesta.
S4. Alinear retención y cursor antiguo con la política existente: conservar retención indefinida y probar que un cursor antiguo continúa siendo consultable tras reabrir SQLite. No añadir TTL, pruning ni `cursor_expired`; si el alcance exigiera expiración efectiva, detenerse y solicitar ajuste.
S5. Registrar evidencia y límites: documentar pruebas, resultados, cursor global, semántica de reconexión, retención y límite de 600 líneas.

## Tasks

- [x] T1: Caracterizar filtrado por Job, cursor global exclusivo ascendente y JSON existente.
- [x] T2: Probar paginación, filtro, retención y reanudación después de reabrir SQLite.
- [x] T3: Probar que una escritura CLI puede completarse sin una lectura SQLite abierta.
- [x] T4: Registrar evidencia, límites y mediciones de diff en el PDD de progreso.

## Log

- L1: Requisitos recuperados del board SQLite; plan aprobado y estado `progress`. Base de trabajo `develop` en `671f1f48341a0c2dc5eb8d116edf6005d91097dc`.
- L2: Las pruebas usan únicamente DB y datos sintéticos en `t.TempDir`; no se modificó código de producción ni esquema.
- L3: Evidencia de ejecución y límites registrados en `pdd/progress/query-job-events-by-cursor-a20.md`; no se cerró issue, abrió PR ni ejecutó reviewer automático.