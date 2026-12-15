# Task: [A30] Evaluar pipeline con canales

Slug: evaluate-worker-pipeline-a30
Status: review
Date: 2026-12-15

## Context

Issue #56; comparar la contención medida en el worker SQLite actual con los costes y límites de la propuesta #14. La base inicial es `develop` en `ee039158c22638bcc12cd15d9de774301d6254c0`.

## Specs

S1. Mapear el worker existente: claims, ejecuciones, admission local, SQLite CAS/reintentos, mutaciones y heartbeat.
S2. Medir con Pool y SQLite temporal concurrencias 1/2/4/8, Jobs sintéticos, max active, claims únicos, latencia Claim y errores busy/locked observables, sin umbrales de host.
S3. Comparar estructuralmente con la propuesta de #14 y separar lo que no puede afirmarse sin implementar un candidato.
S4. Registrar decisión y seguimiento, preservar CAS/fencing/eventos y dejar #14 abierta.

## Tasks

- [x] T1: Auditar el Pool, admission gate y caminos actuales de escritura/contención.
- [x] T2: Implementar y ejecutar la prueba temporal de contención del worker actual.
- [x] T3: Escribir la comparación estructural y la decisión respecto a #14.
- [x] T4: Validar PDD, pruebas dirigidas, race, diff y revisión manual.

## Log

- L1: PDD scaffolded para A30 tras verificar merge PR #146, cierre #55 y dependencias #37/#55.
- L2: Caracterización local con SQLite temporal y 32 Jobs; a concurrency 8, p95 Claim 23.340 ms; cero errores busy/locked devueltos. No mide el candidato de #14.
- L3: Suite workerpool, prueba dirigida con race, vet y diff-check pasan. Sin cambios de producción.
