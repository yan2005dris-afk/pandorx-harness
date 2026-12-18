# Task: Observabilidad y métricas por intento (JOB-12)

Slug: job-observability-j12
Status: proposed
Date: 2026-12-17

## Context

Observabilidad y métricas por intento (JOB-12, #13). Auditoría en
`docs/architecture/job-observability-j12.md`; decisiones irreversibles en
`docs/decisions/0036-per-attempt-observability.md`; plan en
`pdd/progress/job-observability-j12.md`.

Construye sobre JOB-08 (#9, reintentos durables con `RetryCount`, `NextAttemptAt`,
`LastErrorCode` y evento `retry_scheduled`), JOB-09 (#10, cancelación controlada), JOB-10 (#11,
scheduling multiproveedor, `Retry-After`, cooldowns y fallback explícito) y JOB-11 (#12, lotes de
hijos y `budget_lines`), ya integrados. No duplica el journal de eventos, los step records
sellados, el linaje durable ni `agent_spans`.

## Specs

S1. Métricas por Job e intento derivadas de datos durables existentes: `job stats` proyecta
conteos, esperas, duraciones, estados y errores desde `delegation_jobs`, `delegation_attempts`,
`delegation_group_events`, `delegation_child_decisions` y `step_records`; sin tabla de métricas ni
columnas de contadores; una métrica no medida se reporta desconocida, nunca cero.

S2. Identidad del intento estable y correlacionable: `delegation_attempts.id` más la clave
`(job_id, lease_generation)` (porque `attempt_number = lease_generation` y hay unicidad); los
eventos se correlacionan por `job_id` + `lease_generation` y los pasos por `lineage_id`/`step_id`;
no se añade `attempt_id` al journal.

S3. Tokens y coste por intento solo cuando el adaptador los reporte y sean atribuibles: se leen
`StepRecord.TokensIn/Out/CostUSD` con sus banderas `*Measured`; la atribución por ventana de
intento marca ambigua/desconocida cuando las ventanas se solapan o faltan timestamps; los totales
del Job salen del linaje.

S4. Agregación y exposición por CLI sin servicio nuevo: `job stats`, `job attempts` (sobre
`ListAttempts`, ya implementado) y `detail` visible en `job events`; el export OpenTelemetry se
reutiliza (`telemetry --format=otlp`) y no se inventan spans desde eventos.

S5. Sanitización por construcción: las métricas y el `detail` solo llevan números, duraciones y
códigos saneados; nunca prompt, output, error de texto ni secretos; se sanea `attributes_json` de
los spans como ya se hace con `input_text`/`output_text`.

S6. Retención explícita y manual: un comando de poda exige corte temporal y dry-run previo, solo
borra registros terminales más antiguos que el corte, nunca trabajo abierto, lotes abiertos ni
filas de grupo, y conserva los resultados sellados de los lotes.

S7. Presupuestos de tokens/coste partidos: JOB-12 mide y reporta; el *enforcement* (parada dura,
ventana por proveedor, aviso) queda en una unidad de seguimiento porque el uso es desconocido en
llamadas fallidas y un presupuesto nunca debe bloquear por desconocido; el presupuesto de
corrección (`budget_lines`) es otro presupuesto y no se toca.

S8. Compatibilidad y entrega: sin migración de esquema (workspace v16); comandos existentes
intactos por defecto; cada Work Unit ≤600 líneas contra su base inmediata y con pruebas propias.

## Tasks

- [x] T1: WU1 - modelo de lectura por Job e intento y `pandorx job stats`.
- [x] T2: WU2 - `pandorx job attempts` y `detail` en `job events`.
- [x] T3: WU3 - tokens y coste por Job e intento desde step records.
- [x] T4: WU4 - saneamiento de atributos de span y poda manual con dry-run.
- [x] T5: WU5 - documentación de usuario y verificación final (`go test ./...`, `-race`, validación PDD).

## Log

- L1: Task creado desde la auditoría JOB-12. Pendiente de aprobación humana del plan antes de
  tocar código de producción.
- L2: WU1 implementada: `job stats` proyecta intentos, esperas, duraciones y conteos por causa con
  desconocido ≠ cero; sin migración (v16).
- L3: WU2 implementada: `job attempts` (texto y `--json`) sobre `ListAttempts` con proveedor/modelo
  efectivos o `unknown`, `detail` visible en el texto de `job events` y desglose de
  `retry_scheduled` (delay/retry_after/jitter/capped) por intento en `job stats`; el desglose se
  marca desconocido si el detalle falta o está truncado. `job stats --by` sigue pendiente para WU3
  por presupuesto de PR. Sin migración (v16).
- L4: WU3 implementada: `job stats` y `job attempts` muestran uso medido (tokens in/out, total y
  coste) por intento y total del Job; la atribución usa `attempt.step_id` o la ventana
  `[started_at, finished_at]`, marca el intento ambiguo/desconocido en solapes o ventanas
  incompletas y nunca reparte ni duplica; el total del Job sale del linaje. `job stats --by` se
  aplaza: el presupuesto del PR no cubre un contrato de agrupación probado y sin ambigüedad. Sin
  migración (v16).
- L5: WU4 implementada: `attributes_json` de spans se valida como objeto y cada texto se sanea y
  acota como `input_text`/`output_text` (JSON inválido o no objeto → `{}`); `job prune` y
  `trace prune` exigen `--before`, informan por defecto y solo borran con `--apply`, en transacción,
  limitados a historia terminal anterior al corte y sin tocar Jobs abiertos, filas de grupo, padres
  del ledger de lotes ni resultados sellados. Sin migración (v16).
- L6: WU5 implementada: `job stats` (desconocido ≠ cero y ambigüedad de uso), `job attempts`,
  `detail` en `job events`, `job prune` y `trace prune` (dry-run por defecto, `--apply`, `--before`
  obligatorio y protecciones) documentados en `docs/pandorx/cli-configuracion-estado.md` y
  `README.md`. Verificación final en verde: `go build ./...`, `go vet ./...`, `go test -race` de
  los paquetes de la serie y `pdd validate plan` (normal y `--strict`); el mapa criterio → prueba
  está en el plan §14. Sin código de producción nuevo ni migración (v16). Diff WU5: 201/600
  (`pdd pr-size`).
