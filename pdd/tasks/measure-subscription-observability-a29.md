# Task: [A29] Medir observabilidad de la suscripción

Slug: measure-subscription-observability-a29
Status: review
Date: 2026-12-15

## Context

[A29] Medir observabilidad de la suscripción. Issue #55; base para la caracterización: develop con PR #145 mergeado.

## Specs

S1. Caracterizar observabilidad ya existente: Auditar el broker y cliente de suscripción, el polling del dispatcher A25, el registro durable SQLite, job wait/status --watch, group wait y telemetry. Distinguir eventos durables, snapshots de actividad y spans/telemetría de proveedor; citar productores, consumidores, límites y pruebas.
S2. Medir latencia commit a entrega: Con Jobs sintéticos y broker local, medir desde el retorno de una transición SQLite confirmada hasta que el consumidor recibe su evento. Reportar metodología, calentamiento, muestras, p50/p95/p99, SO, Go, SQLite y límites; no convertir el resultado en umbral de CI.
S3. Cuantificar consultas y memoria por suscriptor: Registrar sondeos lógicos por ticker y sentencias SQLite por suscriptor activo, incluyendo inicialización de OpenReadOnly. Contrastar el conteo con código y medición aislada si no requiere hooks globales ni cambios de producción. Medir heap Go retenido con 0/1/2/4/8 suscriptores tras calentamiento y GC; distinguirlo de RSS y buffers del kernel.
S4. Documentar límites y relación con JOB-12: Comparar los resultados con límites reales de conexiones, intervalo de polling, tamaño de lote, timeout/frame y cursores. Enlazar issue #13 y proponer follow-ups solo si la evidencia identifica un hueco; no inventar métricas de proveedor ni afirmar que A29 resuelve #13.

## Tasks

- [x] T1: Auditar y mapear las fuentes de observabilidad actuales
- [x] T2: Crear test reproducible de caracterización para latencia, consultas y heap por suscriptor
- [x] T3: Ejecutar la caracterización y registrar ambiente, resultados y límites
- [x] T4: Relacionar los hallazgos con #13 y validar el diff y la documentación

## Log

- L1: Task scaffolded for slug "measure-subscription-observability-a29": [A29] Medir observabilidad de la suscripción.
- L2: `go test ./cmd/pandorx -run 'TestJobSubscription(PollQueryCount|ObservabilityReport)$' -count=1 -v` pasó el 2026-12-15 en Go 1.27.5-X:nodwarf5, SQLite 3.54.1, linux/amd64. Midió n=50: p50 48.52 ms, p95 93.77 ms, p99 98.67 ms; 4 llamadas SQL interceptadas más el `select 1` de Ping por poll; heap delta (0/1/2/4/8) 0/8112/29032/54408/131064 B. Resultados completos y límites: `docs/architecture/job-subscription-observability-a29.md`.
