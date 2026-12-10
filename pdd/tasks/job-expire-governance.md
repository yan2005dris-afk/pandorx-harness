# Task: Proteger expiración administrativa de jobs

Slug: job-expire-governance
Status: active
Date: 2026-12-10

## Context

Seguimiento del issue #2 tras #16 y #23–#25: el worker ya usa `ExpireClaimed` con fencing, pero la operación administrativa `Expire` acepta cualquier estado no terminal. Este plan limita esa transición y verifica carreras; no garantiza controlar efectos remotos ya aceptados.

## Specs

- S1. La expiración administrativa afecta solo jobs `queued`; no modifica jobs activos, suspendidos ni terminales. Conserva el contrato de error existente cuando no hay fila aplicable.
- S2. La expiración reclamada conserva el fencing por propietario, generación, estado y vigencia. Un lease antiguo no puede expirar la ejecución de otro worker.
- S3. Una carrera `Expire`/`Claim` es atómica en SQLite: si gana el claim, la expiración administrativa falla; si gana la expiración, el claim no ejecuta el job.
- S4. Auditar los consumidores y demás transiciones administrativas en relación con #2; documentar límites, hallazgos y criterios aún pendientes, sin ampliar silenciosamente el alcance a la máquina de estados completa.
- S5. Pruebas de matriz de estados y concurrencia, usando SQLite temporal y conexiones independientes, con `-race` y regresiones del worker.

## Tasks

- [ ] T1: Auditar consumidores internos y contratos de transición existentes.
- [ ] T2: Escribir pruebas de estado y carrera y comprobar el fallo previo.
- [ ] T3: Aplicar la transición restringida y verificar que el fencing sigue intacto.
- [ ] T4: Registrar evidencia y reevaluar #2 sin cerrarlo automáticamente.

## Log

- L1: Plan propuesto después de integrar la serie de cancelación y cerrar #3.
