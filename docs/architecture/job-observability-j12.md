# Observabilidad y métricas por intento (JOB-12 / #13)

Base observada: `origin/develop` en `9b6eb28` (2026-12-17).

Issues relacionadas: [#13](https://github.com/yan2005dris-afk/pandorx-harness/issues/13) (esta auditoría),
[#9](https://github.com/yan2005dris-afk/pandorx-harness/issues/9) (JOB-08, reintentos durables),
[#10](https://github.com/yan2005dris-afk/pandorx-harness/issues/10) (JOB-09, cancelación controlada),
[#11](https://github.com/yan2005dris-afk/pandorx-harness/issues/11) (JOB-10, scheduling multiproveedor),
[#12](https://github.com/yan2005dris-afk/pandorx-harness/issues/12) (JOB-11, delegaciones anidadas).

Decisiones propuestas: [ADR 0036](../decisions/0036-per-attempt-observability.md).
Plan de implementación: `pdd/progress/job-observability-j12.md`.

## Alcance

Inventariar qué se puede responder hoy, por Job y por intento, sobre lo que ocurrió durante la
ejecución: intentos, causa, proveedor/modelo, espera, coste/tokens y resultado. Distinguir lo que ya
se deriva de datos durables existentes de lo que exigiría persistir algo nuevo, y fijar las
decisiones irreversibles antes de escribir código. No se implementa nada en esta unidad.

Fuera de alcance: rediseñar el journal de eventos, el scheduler de JOB-10, la cascada de JOB-09 o
la gobernanza de JOB-11; crear un segundo mecanismo de observabilidad; exporters de red o un
servicio de métricas; presupuestos de tokens/coste como *enforcement* (se decide su partición).

## Resumen ejecutivo

- Ya existe un journal durable de eventos por Job y por grupo con `cause_code`, `lease_generation`,
  `lineage_id`, `actor` y un `detail` JSON acotado
  (`internal/shared/platform/sqlite/schema_workspace.go:227-247`), y una tabla de intentos con una
  fila por claim aceptado (`:190-208`). La mayoría de las métricas del issue se **derivan** de esas
  dos fuentes sin añadir columnas.
- La identidad del intento ya es estable: `delegation_attempts.id` (`da_…`) y la clave durable
  `(job_id, lease_generation)`, porque `attempt_number = lease_generation` y hay
  `UNIQUE (job_id, lease_generation)` (`schema_workspace.go:190-208`;
  `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:639-659`). Los eventos ya
  llevan `job_id` y `lease_generation`, así que se correlacionan sin columna nueva.
- Tokens, coste y latencia por paso ya se sellan con banderas de medición en `StepRecord`
  (`internal/orchestration/domain/receipt.go:87-124`) y ya hay una agregación CLI por proveedor,
  rol y lente con export OTLP (`pandorx telemetry`,
  `internal/orchestration/app/telemetry/service.go:14-41,53-133`). Lo que falta es la dimensión
  Job/intento y la atribución por intento.
- Huecos reales: el historial de intentos no se expone en CLI; `job events` oculta `detail` en
  texto; no hay `job stats`; `lease_recovery_count` y `heartbeat_failures` no son derivables;
  `fallback_decisions` son cadenas dentro del payload sellado; `agent_spans` no correlaciona con
  Job/intento; no hay retención ni poda.
- Recomendación: proyectar métricas desde el journal + intentos + step records (`job stats`),
  exponer historial y detalle ya persistidos, y no migrar el esquema. Si en el futuro hace falta
  persistir algo, migración aditiva a v17 con la regla "desconocido ≠ cero".

## 1. Fuentes durables existentes

### 1.1 Journal de eventos

`delegation_group_events` es el único journal durable de ciclo de vida, compartido por Jobs y
grupos (`internal/shared/platform/sqlite/schema_workspace.go:227-247`):

| Columna | Uso observado |
|---|---|
| `cursor`, `created_at` | Orden y marca temporal de cada transición; permiten reconstruir esperas por diferencia. |
| `group_id`, `job_id`, `ticket_id` | Agrupación por grupo, Job y ticket. |
| `kind` | `job_state` (`internal/project/domain/delegate_group.go:6`) o `pr_published` (`:7`). |
| `from_state`, `state` | Transición exacta. |
| `lineage_id`, `lease_generation` | Correlación con linaje y con el intento (`attempt_number = lease_generation`). |
| `actor`, `cause_code` | Quién y por qué; el catálogo está en `delegate_group.go:9-41`. |
| `detail` | JSON acotado a 512 bytes por `maxJobEventDetail` (`internal/project/adapters/sqlite/delegate_job_events_sqlite.go:18-38`). |

Índices por grupo y por Job con cursor (`schema_workspace.go:246-247`). La escritura es
transaccional con la mutación del Job (`delegate_job_events_sqlite.go:57-106`). El `detail` solo lo
escriben hoy dos decisiones de scheduling:

- `retry_scheduled`: `{"delay_ms":…,"capped":…,"jitter_ms":…,"source":"backoff|retry_after"}`
  más `retry_after_ms` cuando el proveedor lo anunció
  (`internal/project/domain/delegate_retry_after.go:61-71`;
  `cmd/pandorx/worker_cmd.go:390-425`).
- `provider_cooldown_set`: `{"scope":…,"until_ms":…,"reason_code":…,"source":…,"capped":…}`
  (`internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:869-877`).

No hay `attempt_id` en el journal y no hace falta: `(job_id, lease_generation)` ya identifica el
intento de forma única (ver §3).

### 1.2 Intentos

`delegation_attempts` guarda un registro por claim aceptado (`schema_workspace.go:190-208`;
tipo en `internal/project/domain/delegate_attempt.go:25-43`):

`id`, `job_id`, `attempt_number` (= `lease_generation`), `lease_generation`, `claimed_by`,
`claimed_at`, `provider`, `model`, `state`, `started_at`, `finished_at`, `result_code`,
`error_code`, `lineage_id`, `step_id`.

Hechos verificados:

- La fila se inserta en el mismo CAS del claim (`delegate_job_repository_sqlite.go:617-659`);
  `provider`/`model` se rellenan al cerrar el intento (`delegate_job_events_sqlite.go:78-98`), no
  al reclamar. Un intento que pierde el lease por expiración conserva `provider`/`model` NULL
  (`delegate_job_repository_sqlite.go:929-934`).
- `started_at` lo escribe `StartAttempt` justo al entrar en ejecución
  (`delegate_job_repository_sqlite.go:708-735`; llamada única del worker en `cmd/pandorx/worker_cmd.go:360`).
- `finished_at` se escribe en `Complete` (`:742-761`), `Fail` (`:765-783`), `FailProvider`
  (`:785-803`), `ScheduleRetryWithDetail` (`:809-842`), pausas (`:1149-1185`, `:1187-1226`) y
  expiración de lease (`:929-934`).

`ListAttempts` ya existe en repositorio y servicio (`delegate_job_repository_sqlite.go:1057-1093`;
`internal/project/app/delegate_jobs/service.go:140-147`) pero **ningún comando lo usa**: solo
pruebas (`cmd/pandorx/heartbeat_test.go:63`, `internal/project/adapters/sqlite/delegate_job_lease_test.go:133-170`).

### 1.3 Job actual

`delegation_jobs` (`schema_workspace.go:139-180`) es el **estado actual**, no historial:
`retry_count`, `max_attempts`, `next_attempt_at`, `last_error_code`, `result_code`,
`lease_generation`, `claimed_by`, `queued_at`, `started_at`, `heartbeat_at`, `finished_at`,
`lineage_id`, `step_id`, `group_id`, `role`, `provider`, `model`, `budget_lines`.

Semántica de sobrescritura confirmada por el dominio y el DDL: `QueuedAt` es "the last time the
job entered the queue (enqueue or resume)" (`internal/project/domain/delegate_job.go:140-141`),
`StartedAt` es "the current execution (last claim)" (`:143-144`), `HeartbeatAt` se renueva en
cada latido (`delegate_job_repository_sqlite.go:1267-1300`). Por eso el `queued_at` del Job no
sirve para reconstruir esperas de intentos pasados; sí sirven `attempt.claimed_at` y los eventos.

### 1.4 Lotes, hijos y reservas nativas

- `delegation_child_decisions` guarda la decisión del lote, el modo `pandorx`/`native` y el
  `results_json` sellado (`schema_workspace.go:210-219`;
  `internal/project/domain/child_batch.go:64-78`).
- `delegation_job_groups` agrupa el lote (`schema_workspace.go:221-225`) y
  `delegation_jobs.group_id` da la pertenencia hijo→lote.
- Las reservas nativas están en `native_fallback_attempts` (`schema_workspace.go:269-280`), con
  `runtime`, `cause`, `state` y evidencia, no ligadas a un Job.
- `delegation_provider_cooldowns` guarda solo el **estado actual** del cooldown por scope
  (`schema_workspace.go:249-257`); su historial vive en los eventos `provider_cooldown_set`.

### 1.5 Linajes y pasos sellados

`lineages`, `step_records` y `receipts` (`schema_workspace.go:8-43`) son la fuente de tokens,
coste, latencia y resultado por paso. `StepRecord`
(`internal/orchestration/domain/receipt.go:87-124`) lleva `provider`, `model`, `TokensIn/Out`,
`CostUSD`, `DurationMs`, banderas `*Measured`, `FailedAttempts` y `FallbackDecisions`. El recibo
terminal lleva `Counters` con correcciones y coste/tokens del orquestador (`:37-62,250-285`).
`step_records` no tiene `job_id` ni `attempt_id`; el puente es `delegation_jobs.lineage_id` /
`delegation_attempts.lineage_id` y `step_id`.

### 1.6 Spans

`agent_spans` (`schema_workspace.go:313-334`) guarda un árbol Phoenix-style con `trace_id`,
`span_id`, `parent_span_id`, `span_kind`, `status`, `summary`, texto de entrada/salida saneado y
truncado, hashes, `attributes_json`, `started_at`, `ended_at` y `duration_ms`. Hechos:

- Solo lo escribe `pandorx trace span` (`cmd/pandorx/trace_cmd.go:60`); el worker no registra
  spans. `RecordSpan` está en `internal/orchestration/adapters/sqlite/span_store_sqlite.go:24-55`.
- No hay columna de Job, grupo ni intento.
- `TraceEnv` existe (`internal/orchestration/app/trace/spans.go:70-86`) pero no tiene ningún
  llamador de producción.
- `NormalizeSpan` sanea y acota `input_text`/`output_text`, pero **no** `attributes_json`
  (`spans.go:122-156`).

## 2. Inventario por métrica

Leyenda de estado: **disponible** (dato directo), **derivable** (se calcula de datos durables),
**parcial** (solo en algunos casos), **desconocida** (no hay dato ni forma de obtenerlo hoy).

| Métrica | Estado | Fórmula / fuente | Límite verificado |
|---|---|---|---|
| `queue_wait_time` | derivable | Intento 1: `attempt.claimed_at − job.created_at`. Reintento: `attempt[n].claimed_at − attempt[n-1].finished_at` (espera real entre intentos); el desglose backoff/retry-after sale de `retry_scheduled.detail`. Reanudación: `claimed_at − evento de reanudación` (`human_answer`, `child_checkpoint`, `suspended_job_resolved`). | `job.queued_at` solo conserva el último valor (`delegate_job.go:140-141`); hay que usar intentos + eventos. |
| `execution_time` | disponible | `attempt.finished_at − attempt.started_at`. | `started_at` NULL si el intento nunca llegó a ejecutar; entonces desconocida, no cero. |
| `total_duration` | derivable | Terminal: `job.finished_at − job.created_at`. En curso: `now − created_at`, desglosado con los eventos de claim/retry/pausa. | `finished_at` es del estado actual; el intervalo se reconstruye desde el journal. |
| `attempt_count` | disponible | `COUNT(delegation_attempts)`; también `lease_generation` del Job. | `retry_count + 1` no cuenta reanudaciones ni reclaims. |
| `retry_count` | disponible | `delegation_jobs.retry_count` (`:155-157`); coincide con `COUNT(cause='retry_scheduled')`. | Solo reintentos pre-efecto (JOB-08). |
| `lease_recovery_count` | **desconocida** | `lease_recovered` está definido (`delegate_group.go:18`) pero nunca se emite; `Recovered` siempre es `false` (`delegate_job_repository_sqlite.go:638`) porque los leases expirados se finalizan como `failed` antes del claim (`:393,897-942`). | Proxy disponible y distinto: `COUNT(cause='lease_expired_indeterminate')`. |
| `heartbeat_failures` | **desconocida** | Los fallos de latido solo van al log del proceso (`cmd/pandorx/worker_cmd.go:413`), no a la base. | Proxy: leases expirados (`lease_expired_indeterminate`). |
| `input_tokens`, `output_tokens`, `total_tokens` | parcial | `StepRecord.TokensIn/Out` con `*Measured` (`receipt.go:100-105`); agregación existente en `telemetry` (`service.go:135-171`). Por Job: unir `delegation_jobs.lineage_id → step_records.lineage_id`. Por intento: por `attempt.step_id` o ventana `started_at..finished_at`. | No hay tokens en `delegation_attempts` ni en eventos; un intento fallido pre-efecto no tiene step record y su uso es desconocido. |
| `provider_errors` | disponible por intento | `attempt.error_code`/`result_code` (saneados, `delegate_job_events_sqlite.go:108-120`), `job.last_error_code`, `cause='provider_failed'`. | Las llamadas fallidas dentro de un paso con fallback no generan intento ni step record; `FailedAttempts` solo guarda nombres de proveedor (`receipt.go:115-118`). |
| `fallback_count` | derivable | `StepRecord.FallbackDecisions` (`receipt.go:119-121`) con gramática `from -> to (cause)` (`internal/orchestration/app/run_flow/explicit_failover_strategy.go:133`) y `FailedAttempts`; se leen del payload JSON de `step_records`. | No hay columnas tipadas ni índice; hay que decodificar el payload. |
| `child_job_count` | disponible | `COUNT(delegation_jobs WHERE group_id = …)`; unidades del `results_json` (`child_batch.go:52-69`). | Requiere el lote; los nativos no son Jobs. |
| `correction_count` | disponible | `COUNT(step_records.kind='correction')` o `receipt.counters.correction_attempts` (`receipt.go:48-52`). | Por linaje, no por intento. |
| `human_wait_time` | derivable | Pares de eventos por Job: `needs_input`/`awaiting_review` → `human_answer`/`child_checkpoint`/`suspended_job_resolved` (`delegate_group.go:28-32`). | Si el proceso murió entre ambos, el evento de reanudación existe igualmente (CAS administrativo). |

## 3. Dimensiones de agrupación

| Dimensión | Dónde vive | Cobertura |
|---|---|---|
| Proyecto | Una base SQLite por proyecto (`storage.ProjectDBPath(dir)`); no hay columna | Implícita: agregar por proyecto = agregar en su base |
| Job | `delegation_jobs.id` | Completa |
| Intento | `delegation_attempts.id`; clave `(job_id, lease_generation)` | Completa y estable |
| Grupo / lote | `delegation_jobs.group_id`, `delegation_child_decisions` | Completa |
| Proveedor / modelo | `delegation_jobs.provider/model` (pedido), `delegation_attempts.provider/model` (efectivo al cerrar), `step_records.provider/model` (efectivo por paso) | Parcial en intentos con lease perdido (NULL) |
| Rol | `delegation_jobs.role`; `step_records.kind` | Completa |
| Worker | `delegation_attempts.claimed_by`; `delegation_jobs.claimed_by` (actual) | Completa por intento |
| Tipo de error | `attempts.error_code`/`result_code`; `events.cause_code` | Completa para errores de intento; parcial para fallbacks internos |
| Estado terminal | `delegation_jobs.state`; `delegation_attempts.state` (`delegate_attempt.go:12-23`) | Completa |
| Modalidad | `delegation_child_decisions.mode` (`pandorx`/`native`), `native_fallback_attempts.runtime` | Solo por lote/reserva nativa; **no hay modalidad por Job** |

## 4. Eventos propuestos frente al journal existente

El journal ya es un flujo `kind` + `cause_code` + `detail`. La propuesta del issue usa nombres con
puntos; crear ese namespace como segundo mecanismo duplicaría el existente. El mapeo es:

| Propuesto | Existente hoy |
|---|---|
| `job.enqueued` | `cause=created` (`delegate_job_repository_sqlite.go:295`) |
| `job.claimed` | `cause=claimed` (`:660`) |
| `job.started` | Sin evento; `delegation_attempts.started_at` (`:708-735`) |
| `job.paused` | `cause=needs_input` / `awaiting_review` (`:1149-1226`) |
| `job.resumed` | `cause=human_answer` / `child_checkpoint` / `suspended_job_resolved` (`:1249-1265`, `delegate_child_decisions.go:114`) |
| `job.completed` | `cause=completed` (`:749-750`) |
| `job.failed` | `cause=worker_failed` / `provider_failed` / `lease_expired_indeterminate` (`:772-773,792-793,935`) |
| `job.expired` | `cause=queue_expired` / `claimed_expired` (`:949-950,969`) |
| `job.skipped` | `cause=skipped` (`:988`) |
| `job.cancel_requested` | `cause=cancellation_requested` (`:1431`) |
| `job.cancelled` | `cause=cancellation_confirmed` / `reconciled` / `indeterminate` (`:1609`) |
| `attempt.*` | `retry_scheduled` con `detail` + transiciones de `delegation_attempts` |
| `lease.*` | `lease_expired_indeterminate`; `lease_recovered` sin emisor |
| `delegation.child_*` | `cause=child_checkpoint` |
| `provider.fallback` | No es evento: `StepRecord.FallbackDecisions` + `provider_cooldown_set` |

## 5. Tokens, coste y la regla de desconocido

El repo ya implementa "desconocido ≠ cero" en dos sitios y esta auditoría los reutiliza:

- `StepRecord` guarda `TokensInMeasured`, `TokensOutMeasured`, `CostMeasured` como `*bool`
  (`receipt.go:100-105`). Un valor cero con bandera `true` es un cero medido; sin bandera y cero es
  desconocido.
- `telemetry` solo suma valores medidos y publica cuántos lo fueron
  (`internal/orchestration/app/telemetry/service.go:135-171`), con `Skipped` cuando el payload no
  decodifica (`:37-40`).

Los adaptadores ya reportan medición cuando el proveedor la da: Claude, Codex, Gemini,
Antigravity, Junie (`internal/orchestration/adapters/providers/*/*.go`, p. ej.
`claude.go:210-213`, `antigravity.go:162-165`, `junie.go:286-289`). Cuando el adaptador no la
reporta, la bandera queda `false` y la métrica es desconocida, nunca cero.

Lo que falta no es el dato sino la **atribución**: `step_records` no referencia el intento. Un
`StepRecord` es un paso de linaje (orquestador, implementer, lente, corrección), no una llamada de
proveedor. `delegation_attempts.step_id` solo apunta al paso sellado al cerrar el intento
(`Complete`, `Pause…`), así que leerlo directamente subestima el coste de un intento con varios
pasos. La alternativa sin migración es atribuir cada step record al intento cuya ventana
`[started_at, finished_at]` contiene su `sealed_at`, y marcar desconocido cuando dos ventanas se
solapan (lease expirado mientras el worker viejo seguía vivo).

## 6. Agregación y exposición existentes

- `pandorx telemetry [lineage-id]` agrega `step_records` por proveedor, rol/kind y lente, con
  conteos medidos y export OTLP (`cmd/pandorx/telemetry_cmd.go:26-112`;
  `internal/orchestration/app/telemetry/service.go:53-133`;
  `internal/orchestration/app/telemetry/otlp.go:60-140`). No tiene dimensión Job ni intento.
- `pandorx status <job_id>` proyecta estado, fase, rol, proveedor/modelo, pasos sellados y latido
  (`cmd/pandorx/status_cmd.go:121-179`;
  `internal/orchestration/adapters/delegation/task_status.go:48-81`). No lista intentos.
- `pandorx job events <job_id>` lista el journal; el JSON incluye `detail`, pero el texto no lo
  imprime (`cmd/pandorx/job_events.go:13-45`).
- `pandorx job wait` devuelve métricas **efímeras** de la espera (consultas, llamadas del
  coordinador, tokens), no persistidas (`cmd/pandorx/job_group_wait.go:18-39`).
- No existe `job stats`, `job attempts` ni una vista TUI de métricas.

## 7. Trazas y OpenTelemetry

Ya hay una traza exportable: `telemetry --format=otlp <lineage-id>` convierte linaje y step records
en un payload OTLP/HTTP JSON con atributos `pandorx.lineage_id`, `kind`, `provider`, `model`,
`tokens_in`, `tokens_out` y `cost_usd` (`internal/orchestration/app/telemetry/otlp.go:60-140`).
Por tanto JOB-12 no debe escribir un exporter nuevo: si se quiere OTel-ready, se reutiliza ese y,
si hace falta, se añaden atributos de Job/intento cuando exista traza.

`agent_spans` no es esa traza: no tiene identidad de Job ni de intento, y en producción nadie
propaga `PANDORX_TRACE_ID` (`spans.go:70-86`). Usarlo para métricas por intento obligaría a
inventar una correlación que hoy no existe; el ADR 0035 ya lo descartó como árbol de delegación.

## 8. Información sensible y retención

Lo que ya está protegido:

- `detail` se acota a 512 bytes y solo lo construyen números y códigos tipados
  (`delegate_retry_after.go:61-71`; `delegate_job_repository_sqlite.go:874`).
- Códigos de intento saneados: minúsculas, `[a-z0-9_.-]`, máximo 64 (`delegate_job_events_sqlite.go:108-120`).
- Motivo de cancelación saneado y separado del journal (`delegate_job.go:37-40`;
  `internal/project/app/delegate_jobs/cancel_reason.go:16-60`).
- Spans: entrada/salida saneadas (patrones de secreto) y truncadas (`spans.go:88-120,122-156`).

Lo que falta:

- `attributes_json` de spans no se sanea (`spans.go:143-155`).
- El truncado de `detail` es por bytes, así que puede cortar un JSON por la mitad
  (`delegate_job_events_sqlite.go:30-33`); cualquier consumidor debe tolerar JSON inválido.
- No hay política ni comando de retención: ni `delegation_group_events`, ni
  `delegation_attempts`, ni `agent_spans` se podan. El contenido sensible de verdad está en
  `delegation_jobs.output/error/question/user_answer` (`schema_workspace.go:162-170`) y en
  `step_records.payload` (output completo del paso), no en las métricas.

Regla propuesta: las métricas son números y códigos; nunca copian prompt, output ni error de
texto. Retención explícita y manual, nunca automática, y nunca sobre trabajo abierto.

## 9. Huecos verificados

- **G1. Historial de intentos sin superficie.** `ListAttempts` existe y ninguna CLI lo consume
  (`delegate_job_repository_sqlite.go:1057-1093`; `job_cmd.go:34`).
- **G2. Detalle de eventos oculto en texto.** `job events` imprime cursor, transición, actor,
  causa y generación, pero no `detail` (`job_events.go:33`).
- **G3. Tokens/coste sin dimensión Job/intento.** `telemetry` agrega por proveedor, kind y lente;
  `delegation_attempts` no guarda uso y `step_records` no referencia el intento
  (`telemetry/service.go:53-133`; `schema_workspace.go:190-208`).
- **G4. Recuperación de lease y fallos de latido no medibles.** `lease_recovered` sin emisor,
  `Recovered` siempre `false`, latido solo en log (`delegate_group.go:18`;
  `delegate_job_repository_sqlite.go:393,638,897-942`; `worker_cmd.go:413`).
- **G5. Fallback no tipado.** Solo cadenas `from -> to (cause)` dentro del payload sellado
  (`explicit_failover_strategy.go:133`; `receipt.go:119-121`).
- **G6. Cooldown sin vista.** Solo el snapshot actual (`schema_workspace.go:249-257`) y el detalle
  del evento; ningún comando los muestra (`job_events.go:33`).
- **G7. Spans no correlacionables.** Sin columnas de Job/intento/grupo, `TraceEnv` sin uso y
  atributos sin sanear (`schema_workspace.go:313-334`; `spans.go:70-86,143-155`).
- **G8. Sin retención.** Ningún `DELETE`/poda de eventos, intentos o spans; el contenido vive en
  `output` y `payload` (`schema_workspace.go:162-170`).
- **G9. Detalle truncado a mitad de JSON.** `detail[:512]` (`delegate_job_events_sqlite.go:30-33`).
- **G10. Riesgo de duplicar el mecanismo.** El issue propone un namespace de eventos con puntos; el
  journal ya tiene `kind` + `cause_code` + `detail` (`delegate_group.go:5-34`). Hay que mapear, no
  crear un segundo flujo.

## 10. Qué es derivable y qué requeriría persistir

**Derivable sin cambios de esquema**

- Conteos e identidades: intentos, reintentos, generaciones, estados, workers, grupos, hijos.
- Duraciones: espera en cola, ejecución, total y espera humana, a partir de intentos + eventos.
- Errores: códigos por intento y causa por evento.
- Tokens/coste a nivel de linaje/Job y por paso, con banderas de medición.
- Fallbacks: conteo decodificando `fallback_decisions`, con causa y proveedores.
- Correcciones: por step record o recibo.
- Cooldowns: evento `provider_cooldown_set` (historial) y snapshot actual.

**Requeriría persistir algo nuevo (solo si se decide que vale la pena)**

- Fallos de latido reales (hoy solo proxy por lease expirado).
- Recuperación de lease real: basta emitir el `lease_recovered` ya definido si se reintroduce la ruta; hoy no existe.
- Atribución exacta de step records a intentos: `attempt_id` nullable en `step_records` (migración v17) o aceptar la regla de ventana del ADR.
- Fallback tipado (proveedor origen/destino/causa en columnas o JSON versionado) si se quiere consultar sin decodificar texto.
- Retención: es borrado, no persistencia.

**No disponible con los datos actuales**

- Modalidad por Job (solo hay modo por lote y runtime nativo).
- Coste/tokens de llamadas que fallaron dentro de un paso: los adaptadores no reportan uso en error.
- Coste cuando el adaptador no lo reporta: desconocido por diseño.

## 11. Recomendación

1. No migrar el esquema en JOB-12: `job stats` como proyección del journal, intentos, lotes y
   step records; desconocido cuando falte el dato.
2. Identidad del intento: `delegation_attempts.id` + `(job_id, lease_generation)`; sin
   `attempt_id` en eventos.
3. Exponer lo ya persistido: `job attempts`, `detail` en `job events`, cooldown actual.
4. Tokens/coste por intento: sumar step records medidos por ventana de intento con regla de
   solapamiento; si no hay medición, desconocido.
5. Reutilizar `telemetry` y su export OTLP; no crear exporter ni servicio nuevos.
6. Sanear atributos de span y definir retención manual y explícita.
7. Partir los presupuestos: JOB-12 mide y reporta; el *enforcement* de tokens/coste queda en una
   unidad de seguimiento porque no hay uso medido en todos los fallos y nunca debe bloquear por
   desconocido.

## 12. Evidencia de exploración

| Consulta | Resultado |
|---|---|
| `gh issue view 13 --comments` | Métricas, eventos, protección de información y criterios de aceptación; nota de JOB-08: contabilidad acumulada entre intentos pendiente |
| Lectura de `schema_workspace.go`, `engine.go` | Esquema v16; tablas de jobs, intentos, eventos, cooldowns, reservas nativas, linajes, step records, spans |
| Lectura de `delegate_job_repository_sqlite.go`, `delegate_job_events_sqlite.go`, `delegate_job_group_repository_sqlite.go` | Claim atómico con intento y evento; mutaciones con detalle; intentos y eventos consultables; cooldown durable |
| Lectura de `delegate_retry_after.go`, `delegate_group.go`, `delegate_attempt.go` | Cálculo de espera con tope/jitter; catálogo de causas; modelo de intento |
| Lectura de `receipt.go`, `run_delegated.go`, `explicit_failover_strategy.go` | StepRecord con tokens/coste medidos, fallbacks y failed attempts; agregación por linaje |
| Lectura de `telemetry/*`, `telemetry_cmd.go`, `otlp.go` | Agregación existente por proveedor/kind/lente y export OTLP |
| Lectura de `job_events.go`, `job_cmd.go`, `status_cmd.go`, `task_status.go`, `job_group_wait.go` | Exposición CLI actual; sin `job stats` ni intentos; métricas de espera efímeras |
| Lectura de `spans.go`, `span_store_sqlite.go`, `trace_cmd.go` | Spans sin identidad de Job; TraceEnv sin uso; atributos sin sanear |
| `grep` de `lease_recovered`, `Recovered`, `finalizeExpiredLeases`, `prune`, `attempt_id` | Recuperación de lease sin emisor; sin poda; attempt id solo en lease/attempts |
| `pandorx memory search` | No disponible en este worktree: no hay base inicializada y no se abrió la base del proyecto principal para no mutarla |

No se ejecutaron pruebas ni se modificó código de producción en esta exploración.
