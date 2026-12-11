# Task: [A14] Definir y probar una política mínima de recuperación

Slug: minimal-recovery-policy-a14
Status: active
Date: 2026-12-11

## Context

Issue #40 sigue a A13 (#39), integrada en PR #106. `DelegateJob` ya registra una identidad durable por cada Claim exitoso, pero Attempt incluye tanto reclaim como resumes humanos; por tanto, su cantidad no equivale por sí sola a reintentos. El worker persiste fallos como terminales, y la recuperación de un lease vencido vuelve a reclamar un Job `running`. Hay que distinguir esos caminos antes de definir qué es seguro reintentar.

## Specs

- **S1 — Caracterizar recuperación actual:** documentar la clasificación de errores/result codes, failover configurado dentro de una invocación, fallo terminal del Job y reclaim de lease vencido. Identificar efectos posiblemente aceptados y los datos disponibles para distinguirlos.
- **S2 — Política explícita y fail-closed:** definir clases de fallo y decisiones de recuperación. Reintentar solo un fallo tipado como transitorio antes de iniciar un efecto externo; estado incierto, timeout posterior al inicio, pérdida de lease y causa desconocida requieren detenerse/escalar. No cambiar de proveedor sin autorización explícita. El failover existente dentro de un flujo configurado queda separado.
- **S3 — Presupuesto y demora acotados:** definir máximo de reintentos y backoff exponencial acotado como decisión pura sobre un ordinal de retry independiente de `DelegateAttempt`/`lease_generation`. La política no encola ni ejecuta retries, no persiste contador y no cambia comportamiento del worker; integrar scheduling requiere una issue posterior si necesita nuevos estados o esquema.
- **S4 — Verificación:** pruebas de tabla para cada clasificación, fail-closed, límites del presupuesto, demoras y saturación del backoff; sin proveedor real, SQLite persistente ni efectos externos.

## Tasks

- [ ] T1: Caracterizar clasificadores, failover y recovery actual; registrar referencias versionadas en el PDD.
- [ ] T2: Implementar el evaluador puro de la política de recuperación y sus límites explícitos.
- [ ] T3: Probar clasificación, presupuesto y cálculo de demora, incluyendo Unknown/indeterminate.
- [ ] T4: Decidir con evidencia si el scheduling requiere un follow-up separado; no implementarlo en A14.

## Log

- L1: Issue #40 inspeccionada en GitHub; desbloqueada por #39 y dependiente de A12 (#38).
- L2: Memoria consultada: JOB-06 y JOB-08 permanecen como propuestas. No convertir propuestas en contrato sin aprobación.
- L3: Base: `origin/develop` en `78c8ff7595c8a95da7e45d5625686ca8e6443896`, después del merge de A13/PR #106.
- L4: Plan aprobado por el usuario con política de 3 reintentos, backoff 1/2/4 s y cap 30 s; modo de ejecución Pandorx.
