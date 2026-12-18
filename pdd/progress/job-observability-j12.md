# Plan: [JOB-12] Observabilidad y métricas por intento

Slug: job-observability-j12
Status: proposed (pendiente de aprobación humana)
Fecha: 2026-12-17
Issue: [#13](https://github.com/yan2005dris-afk/pandorx-harness/issues/13)
Base: `origin/develop` `9b6eb28` · Worktree:
`.pandorx/worktrees/job-12-observability-audit` (`feat/job-12-observability-audit`)
Auditoría: `docs/architecture/job-observability-j12.md`
ADR: `docs/decisions/0036-per-attempt-observability.md`

## 1. Descripción y alcance

Cerrar la observabilidad por Job e intento reutilizando lo que ya existe, sin un segundo mecanismo.
La auditoría JOB-12 confirmó que el journal `delegation_group_events` (con `cause_code`,
`lease_generation`, `lineage_id` y `detail` acotado), la tabla `delegation_attempts` (una fila por
claim aceptado) y los `StepRecord` sellados (tokens, coste, duración y banderas de medición) ya
contienen casi todo. Lo que falta es la proyección y la exposición: `job stats`, historial de
intentos en CLI, `detail` visible, atribución de tokens/coste por intento, saneamiento de atributos
de span y retención manual.

Alcance:

1. Modelo de lectura por Job e intento (`job stats`) derivado de datos durables existentes, con
   desconocido ≠ cero.
2. Identidad del intento estable: `delegation_attempts.id` + `(job_id, lease_generation)`.
3. Tokens y coste por Job e intento desde step records medidos, con atribución explícita.
4. Exposición CLI: `job stats`, `job attempts` y `detail` en `job events`; OTLP reutilizado.
5. Saneamiento de `attributes_json` de spans y retención manual con dry-run.
6. Partición de presupuestos: medición aquí, *enforcement* en seguimiento.

Fuera de alcance: migrar el esquema (se queda en v16), crear tablas de métricas o un servicio de
métricas, exporters de red nuevos, cambiar el journal de eventos o el catálogo de causas existente,
el árbol de delegación de JOB-11, la cascada de JOB-09, el scheduler de JOB-10, y la aplicación de
presupuestos de tokens/coste (ADR 0036 §7).

Tamaño estimado: XL (~1.600–2.100 líneas con pruebas).
Estrategia de entrega: Stacked PRs por Work Unit (WU1..WU5), cada PR ≤600 líneas contra su base
inmediata y con sus propias pruebas.

## 2. Dependencias previas

Verificado en `origin/develop` `9b6eb28`:

| Capacidad | Dónde existe hoy |
|---|---|
| Journal durable con causa, generación, linaje y `detail` | `delegation_group_events` (`internal/shared/platform/sqlite/schema_workspace.go:227-247`); escritura transaccional (`internal/project/adapters/sqlite/delegate_job_events_sqlite.go:57-106`) |
| Intentos durables por claim con id opaco | `delegation_attempts` (`schema_workspace.go:190-208`); inserción en el CAS (`internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:617-659`) |
| Historial de intentos ya implementado | `ListAttempts` (`delegate_job_repository_sqlite.go:1057-1093`; `internal/project/app/delegate_jobs/service.go:140-147`) |
| Reintentos con `Retry-After`, tope y jitter | `internal/project/domain/delegate_retry_after.go:35-71`; `cmd/pandorx/worker_cmd.go:390-425` |
| Cooldown de proveedor durable | `delegation_provider_cooldowns` (`schema_workspace.go:249-257`); `SetProviderCooldown` (`delegate_job_repository_sqlite.go:844-883`) |
| Fallback explícito y decisiones | `internal/orchestration/app/run_flow/explicit_failover_strategy.go:77-137`; `StepRecord.FallbackDecisions` (`internal/orchestration/domain/receipt.go:119-121`) |
| Tokens/coste por paso con medición | `StepRecord` (`receipt.go:87-124`); agregación `internal/orchestration/app/telemetry/service.go:53-171` |
| Export OTLP existente | `internal/orchestration/app/telemetry/otlp.go:60-140`; `cmd/pandorx/telemetry_cmd.go:26-112` |
| Ledger de lotes y modo nativo/externo | `delegation_child_decisions` (`schema_workspace.go:210-219`); `internal/project/domain/child_batch.go:52-78` |

Dependencias de issue: #13 quedó desbloqueada por #8/#9/#10 y por JOB-11 (#12). No repite JOB-08,
JOB-09, JOB-10 ni JOB-11; los cita.

## 3. Specs numeradas

- **S1 — Métricas por Job e intento derivadas.** `job stats` proyecta conteos, esperas,
  duraciones, estados y errores desde `delegation_jobs`, `delegation_attempts`,
  `delegation_group_events`, `delegation_child_decisions` y `step_records`. Sin tabla de métricas
  ni columnas de contadores. Una métrica no medida se reporta desconocida, nunca cero.
- **S2 — Identidad del intento.** `delegation_attempts.id` es la identidad canónica; la clave
  durable es `(job_id, lease_generation)` porque `attempt_number = lease_generation` y hay
  `UNIQUE (job_id, lease_generation)`. Los eventos se correlacionan con esa clave y los pasos con
  `lineage_id`/`step_id`. No se añade `attempt_id` al journal.
- **S3 — Tokens y coste medidos.** Se leen `StepRecord.TokensIn/Out/CostUSD` con
  `TokensInMeasured/TokensOutMeasured/CostMeasured`. La atribución por intento usa
  `attempt.step_id` o la ventana `[started_at, finished_at]` que contiene `sealed_at`; si las
  ventanas se solapan o faltan timestamps, el uso por intento es ambiguo/desconocido. Los totales
  del Job salen del linaje y no se ven afectados.
- **S4 — Exposición CLI sin servicio nuevo.** `pandorx job stats <job_id> [--json] [--by …]`,
  `pandorx job attempts <job_id> [--json]` y `detail` visible en el texto de `job events`. El
  export OTel-ready es `telemetry --format=otlp <lineage-id>`; no se inventan spans desde eventos.
- **S5 — Sanitización por construcción.** Métricas y `detail` solo llevan números, duraciones y
  códigos saneados; nunca prompt, output, error de texto ni secretos. `attributes_json` de spans se
  sanea como `input_text`/`output_text`.
- **S6 — Retención explícita y manual.** La poda exige corte temporal y dry-run previo; solo borra
  registros terminales anteriores al corte; nunca trabajo abierto, lotes abiertos ni filas de
  grupo; conserva resultados sellados.
- **S7 — Presupuestos partidos.** JOB-12 mide y reporta tokens/coste. El *enforcement* de
  presupuestos queda en una unidad de seguimiento: el uso es desconocido en llamadas fallidas y un
  presupuesto nunca debe bloquear por desconocido. `budget_lines` (presupuesto de corrección) no se
  toca.
- **S8 — Compatibilidad.** Sin migración: workspace v16. Comandos existentes intactos por defecto.
  Cada WU ≤600 líneas contra su base y con pruebas propias.

## 4. Contrato de entrada

- Base workspace SQLite v16 con Jobs, intentos, eventos, lotes y step records de ejecuciones
  reales o sintéticas.
- Job existente con historial de claims (o uno sintético creado en pruebas con `t.TempDir`).
- Step records sellados con banderas de medición; pueden faltar (se reporta desconocido).
- Eventos del journal con `cause_code` y, cuando aplica, `detail` JSON (posiblemente truncado).
- Configuración de workspace resuelta por `resolveJobWorkspace` (`cmd/pandorx/job_cmd.go:41-47`).

## 5. Contrato de salida

- `pandorx job stats <job_id>` devuelve en texto y `--json` métricas por Job y por intento:
  números de intento, estado, proveedor/modelo (o `unknown`), worker, espera en cola, ejecución,
  duración total, espera humana, conteo de hijos/correcciones, códigos de resultado/error y uso de
  tokens/coste con conteos medidos.
- `pandorx job attempts <job_id>` devuelve el historial de intentos ya persistido, con
  proveedor/modelo desconocido explícito cuando falte.
- `pandorx job events <job_id>` muestra `detail` en texto cuando existe; el JSON no cambia.
- `pandorx job prune --before <RFC3339>` informa sin borrar; `--apply` borra solo lo permitido y
  reporta conteos. `pandorx trace prune --before <RFC3339>` hace lo mismo con spans.
- `attributes_json` inválido o no objeto se normaliza a `{}`; los valores string se sanean y
  acotan.
- Ningún comando nuevo escribe contenido de prompt/output en métricas ni eventos.

## 6. Seguridad y resiliencia

- Las métricas son números y códigos: no se copian `output`, `question`, `user_answer`, payloads de
  pasos ni mensajes de proveedor. La frontera de contenido sigue donde está hoy
  (`delegation_jobs.output` y `step_records.payload`), y la poda no la reescribe.
- El `detail` del journal solo lo construyen `RetryAfterDetail.EventDetail` y el detalle de
  cooldown con números y códigos; se mantiene el truncado a 512 bytes y los consumidores toleran
  JSON inválido (G9 de la auditoría).
- Los códigos de intento se sanean antes de persistir (`sanitizeAttemptCode`) y los motivos de
  cancelación conservan su saneador.
- `attributes_json` de spans se valida como objeto JSON y se sanea por valor string con
  `SanitizeAndTruncate`; claves y estructura se conservan, sin secretos ni texto sin acotar.
- La poda es transaccional, idempotente y con dry-run por defecto: `--before` obligatorio,
  `--apply` obligatorio para borrar, solo Jobs terminales (`done`, `failed`, `cancelled`,
  `skipped`, `expired`) con último evento/finalización anterior al corte, nunca Jobs en
  `queued`/`running`/`needs_input`/`awaiting_review_approval`/`cancelling`, nunca filas de
  `delegation_job_groups`, nunca un Job referenciado como padre en `delegation_child_decisions`
  (sellado o abierto: el ledger es la fuente del árbol, ADR 0035), y conserva
  `delegation_child_decisions` y `results_json`.
- Destructive Testing Plan: pruebas destructivas solo con SQLite temporal (`t.TempDir`), Jobs y
  eventos sintéticos, reloj inyectado y dos conexiones independientes para carreras. Se verifica
  la poda en sandbox con rollback (un fallo a mitad no borra nada), el dry-run no muta, la
  concurrencia 1 con poda y claim simultáneos, la equivalencia read-only del esquema v16 y que
  ninguna prueba toca bases, worktrees, procesos ni logs reales del usuario; cada recurso se limpia
  incluso al fallar.

## 7. Archivos afectados

- `internal/project/app/delegate_jobs/` - `stats.go` (modelo puro de métricas con `Known`),
  `job_repository.go` (puerto de lectura segregado) y pruebas.
- `internal/project/adapters/sqlite/` - `delegate_job_stats_repository_sqlite.go` (proyección
  SQL), `delegate_job_prune_repository_sqlite.go` (poda transaccional) y pruebas en SQLite
  temporal.
- `cmd/pandorx/` - `job_stats.go`, `job_attempts.go`, `job_prune.go` (nuevos), `job_events.go`,
  `job_cmd.go`, `trace_cmd.go` y pruebas.
- `internal/orchestration/app/trace/` - `spans.go` (saneamiento de atributos) y pruebas.
- `internal/orchestration/app/telemetry/` - solo si hace falta un atributo Job/intento en el
  export OTLP existente; no se reescribe la agregación.
- `docs/pandorx/cli-configuracion-estado.md` y `README.md` - documentación de los comandos nuevos.
- `docs/architecture/job-observability-j12.md`, `docs/decisions/0036-per-attempt-observability.md`,
  `pdd/tasks/job-observability-j12.md` y este plan - artefactos de decisión.

## 8. Estado actual verificado

**Ya existe y se reutiliza**

- Journal con causa, actor, generación, linaje y `detail` acotado (`schema_workspace.go:227-247`).
- Intentos por claim con id opaco y clave única (`schema_workspace.go:190-208`;
  `delegate_job_repository_sqlite.go:617-659`).
- `ListAttempts` en repositorio y servicio, sin consumidor CLI (`delegate_job_repository_sqlite.go:1057-1093`;
  `job_cmd.go:34`).
- `retry_scheduled` con `delay_ms`/`capped`/`jitter_ms`/`retry_after_ms` (`delegate_retry_after.go:61-71`;
  `worker_cmd.go:390-425`).
- Cooldown durable y su evento (`delegate_job_repository_sqlite.go:844-883`).
- `StepRecord` con tokens/coste medidos, fallbacks y failed attempts (`receipt.go:87-124`).
- `telemetry` por proveedor/kind/lente y export OTLP (`telemetry/service.go:53-133`;
  `otlp.go:60-140`).
- Lotes con modo y resultados sellados (`child_batch.go:52-78`).

**Brechas que este plan cierra** (detalle y citas en `docs/architecture/job-observability-j12.md` §9)

- G1 historial de intentos sin CLI; G2 `detail` oculto; G3 tokens/coste sin dimensión Job/intento;
- G4 recuperación de lease y latidos no medibles (se reportan desconocidos con proxy);
- G5 fallback no tipado (se cuenta decodificando el payload, sin migrar);
- G6 cooldown sin vista; G7 spans no correlacionables y atributos sin sanear;
- G8 sin retención; G9 detalle truncado; G10 no duplicar el namespace de eventos.

## 9. Unidades propuestas

### WU1 - Modelo de lectura por Job e intento y `job stats`

- **Base:** `develop`.
- **Alcance:** S1 y parte de S2.
- **Diseño:**
  - `internal/project/app/delegate_jobs/stats.go`: tipos puros `IntMetric{Value int64; Known bool}`,
    `AttemptStats` y `JobStats` con dimensiones Job/grupo/rol/estado y agregados de espera,
    ejecución, duración total, espera humana, hijos y correcciones.
  - Reglas de espera de la auditoría §2: intento 1 = `claimed_at − created_at`; reintento =
    `claimed_at − attempt[n-1].finished_at` (desglose desde `retry_scheduled.detail`);
    reanudación = `claimed_at − evento de reanudación`. Si falta el dato, `Known=false`.
  - Puerto segregado `StatsReader` en `job_repository.go` (no se engorda la interfaz principal).
  - Adaptador `delegate_job_stats_repository_sqlite.go` con una lectura por Job y consultas por
    eventos ordenados por cursor.
  - `cmd/pandorx/job_stats.go`: `job stats <job_id> [--json] [--by attempt|provider|model|state|error]`;
    en texto `unknown` para métricas no conocidas; registro en `job_cmd.go`.
- **Archivos:** `internal/project/app/delegate_jobs/{stats.go,job_repository.go}`,
  `internal/project/adapters/sqlite/delegate_job_stats_repository_sqlite.go`,
  `cmd/pandorx/{job_stats.go,job_cmd.go}` y pruebas.
- **Estimación:** 450-550 líneas.

### WU2 - Historial de intentos y detalle de eventos en CLI

- **Base:** WU1.
- **Alcance:** S2 y S4.
- **Diseño:**
  - `cmd/pandorx/job_attempts.go`: `job attempts <job_id> [--json]` sobre
    `delegate_jobs.Service.ListAttempts` (ya existente). Columnas: número, attempt id, worker,
    proveedor/modelo o `unknown`, estado, claimed/started/finished, código de resultado/error,
    linaje y paso.
  - `cmd/pandorx/job_events.go`: imprimir `detail` en texto cuando no esté vacío; sin cambio de JSON.
  - `job stats --by attempt` reutiliza la tabla de WU1.
- **Archivos:** `cmd/pandorx/{job_attempts.go,job_events.go,job_cmd.go}` y pruebas.
- **Estimación:** 250-350 líneas.

### WU3 - Tokens y coste por Job e intento desde step records

- **Base:** WU2.
- **Alcance:** S3.
- **Diseño:**
  - En el adaptador de stats: unir `delegation_jobs.lineage_id` y `delegation_attempts.lineage_id`
    con `step_records.lineage_id`, decodificar `payload` como `orchestration.StepRecord` y agregar
    con la misma regla de medición que `telemetry` (`metricMeasured`/`metricMeasuredCost`); la
    función se comparte o se replica documentada, sin importar capas de telemetry desde project.
  - Atribución por intento: `attempt.step_id` si coincide; si no, `sealed_at` dentro de la ventana
    del intento. Solape de ventanas o timestamps faltantes → `Ambiguous=true` y uso por intento
    desconocido; el total del Job se calcula siempre del linaje.
  - El bloque `usage` de `job stats --json` usa los mismos nombres que `telemetry.Aggregation`
    (`tokens_in`, `tokens_out`, `total_tokens`, `cost_usd`, `*_measured_count`).
  - `telemetry` no cambia.
- **Archivos:** `internal/project/adapters/sqlite/delegate_job_stats_repository_sqlite.go`,
  `internal/project/app/delegate_jobs/stats.go` y pruebas.
- **Estimación:** 350-450 líneas.

### WU4 - Saneamiento de atributos de span y poda manual

- **Base:** WU3.
- **Alcance:** S5 y S6.
- **Diseño:**
  - `spans.go`: validar `AttributesJSON` como objeto; cada valor string pasa por
    `SanitizeAndTruncate` con `DefaultMaxSpanPayloadBytes`; JSON inválido o no objeto → `{}`;
    claves conservadas; prueba con patrones de secreto.
  - `cmd/pandorx/job_prune.go`: `job prune --before <RFC3339> [--workspace] [--json]` informa por
    defecto; `--apply` borra en una transacción los eventos del Job y luego el Job (cascade a
    intentos) solo si es terminal y su último evento/finalización es anterior al corte, sin filas
    de grupo, sin ser padre en `delegation_child_decisions` y conservando `results_json`; reporta
    conteos y es idempotente.
  - `trace prune --before <RFC3339> [--apply]`: mismo contrato para `agent_spans`.
  - Ninguna poda toca `output`, `question`, `user_answer` ni `step_records`.
- **Archivos:** `internal/orchestration/app/trace/spans.go`,
  `internal/project/adapters/sqlite/delegate_job_prune_repository_sqlite.go`,
  `cmd/pandorx/{job_prune.go,trace_cmd.go,job_cmd.go}` y pruebas.
- **Estimación:** 400-500 líneas.

### WU5 - Documentación y verificación final

- **Base:** WU4.
- **Alcance:** S8 y verificación.
- **Diseño:**
  - Documentar `job stats`, `job attempts`, `job events` con detalle, `job prune` y `trace prune`
    en `docs/pandorx/cli-configuracion-estado.md` y `README.md`, con la regla desconocido ≠ cero y
    la partición de presupuestos.
  - Verificación: `go test ./...`, `go test -race` en los paquetes tocados, `go vet ./...`,
    `go run ./cmd/pandorx pdd validate plan pdd/progress/job-observability-j12.md --strict`,
    revisión de tamaño por PR (≤600) y prueba manual con base SQLite temporal.
- **Archivos:** `docs/pandorx/cli-configuracion-estado.md`, `README.md` y notas de verificación en
  `pdd/tasks/job-observability-j12.md`.
- **Estimación:** 150-250 líneas.

## 10. Orden, dependencias y entrega

```
WU1 ──▶ WU2 ──▶ WU3 ──▶ WU4 ──▶ WU5
```

- PRs apilados; cada uno ≤600 líneas contra su base inmediata, con pruebas propias y sin tocar
  código de producción fuera de su alcance.
- WU1 primero porque fija el modelo de métricas y `job stats`.
- WU2 depende de WU1 para mostrar la espera por intento en el historial.
- WU3 extiende el adaptador de WU1 con uso medido.
- WU4 es independiente de WU3 en diseño, pero se apila para mantener el orden de revisión.
- WU5 cierra con documentación y verificación; ningún PR cierra #13.

## 11. Riesgos

| Riesgo | Mitigación |
|---|---|
| Atribución de tokens por intento incorrecta por ventanas solapadas | Marcar ambigua/desconocida; nunca repartir ni duplicar; totales del Job desde el linaje |
| JSON de `detail` truncado a mitad | Decodificador tolerante que trata el detalle inválido como desconocido, nunca como cero |
| Poda destructiva de evidencia de auditoría | `--before` obligatorio, dry-run por defecto, `--apply` explícito, solo terminales, transacción con rollback y pruebas destructivas en sandbox |
| Poda en carrera con claim o escritura de eventos | Dos conexiones independientes en prueba; predicado por estado terminal y corte; idempotente |
| `attributes_json` con secretos | Saneamiento por valor con los patrones existentes y truncado; prueba con `sk-`, `ghp_`, `AKIA`, bearer |
| Bases grandes: `job stats` recorre demasiados eventos | Índices existentes por Job/cursor y por estado/secuencia; consultas por Job y `LIMIT`; prueba con Job sintético grande |
| Confundir proveedor pedido con efectivo | `attempt.provider/model` unknown si falta; step record manda para el runtime efectivo |
| Duplicar el namespace de eventos | Mapeo documentado en la auditoría §4; solo causas existentes |
| Presupuestos se cuelan en la observabilidad | ADR 0036 §7: solo medición; enforcement en seguimiento |

## 12. Decisiones propuestas para aprobación humana

Los defaults del ADR 0036 se aplican salvo evidencia mejor; estas son las que el humano debe
confirmar:

1. **Sin migración en JOB-12:** métricas derivadas; si falta algo, v17 aditiva con NULL = desconocido.
2. **Identidad del intento:** `delegation_attempts.id` + `(job_id, lease_generation)`; sin `attempt_id` en eventos.
3. **Tokens/coste por intento por ventana** con solape marcado ambiguo, en lugar de añadir `attempt_id` a step records.
4. **`job stats` en `internal/project/app/delegate_jobs` + adaptador SQLite**, sin servicio ni endpoint nuevos.
5. **Reutilizar OTLP existente** en lugar de inventar spans desde eventos.
6. **Retención manual con dry-run**, sin periodo por defecto ni poda automática.
7. **Presupuestos de tokens/coste partidos:** medición aquí; enforcement en seguimiento.

## 13. Evidencia de exploración

| Consulta | Resultado |
|---|---|
| `gh issue view 13 --comments` | Métricas, eventos y criterios; nota de JOB-08 sobre contabilidad acumulada entre intentos |
| `schema_workspace.go`, `engine.go` | v16; jobs, intentos, eventos con detalle, cooldowns, reservas nativas, linajes, step records, spans |
| `delegate_job_repository_sqlite.go`, `delegate_job_events_sqlite.go` | Claim atómico con intento y evento; `retry_scheduled` y cooldown con detalle; `ListAttempts`; finalización de leases |
| `delegate_retry_after.go`, `delegate_group.go`, `delegate_attempt.go` | Espera con tope/jitter; catálogo de causas; modelo de intento |
| `receipt.go`, `run_delegated.go`, `explicit_failover_strategy.go` | Tokens/coste medidos por paso; fallbacks y failed attempts |
| `telemetry/*`, `telemetry_cmd.go`, `otlp.go` | Agregación por proveedor/kind/lente y export OTLP existentes |
| `job_events.go`, `job_cmd.go`, `status_cmd.go`, `task_status.go`, `job_group_wait.go` | Sin `job stats` ni `job attempts`; `detail` no impreso; métricas de espera efímeras |
| `spans.go`, `span_store_sqlite.go`, `trace_cmd.go` | Spans sin identidad de Job; TraceEnv sin uso; atributos sin sanear |
| `grep` de `lease_recovered`, `Recovered`, `finalizeExpiredLeases`, `prune`, `attempt_id` | Recuperación sin emisor; sin poda; attempt id solo en lease/intentos |
| `pandorx memory search` | No disponible en el worktree (base no inicializada); no se abrió la base principal para no mutarla |

No se ejecutaron pruebas ni se modificó código de producción en esta exploración.

## 14. Estado final y verificación (WU5)

Estado: implementado (WU1-WU5); pendiente de revisión humana y de publicar los PRs
apilados. #13 no se cierra desde esta serie.

La sesión de GitHub no estuvo disponible al cerrar la unidad, así que este mapa contrasta los
criterios con las specs S1-S8 capturadas en el ticket local
(`pdd/tasks/job-observability-j12.md`), no con el cuerpo en línea de #13. Si el cuerpo de la
issue difiere, este mapa es el punto a revisar.

### 14.1 Mapa criterio → prueba

| Criterio | Prueba(s) | Qué demuestra |
|---|---|---|
| S1 Métricas derivadas, desconocido ≠ cero | `TestJobStatsProjectsAttemptsCausesUnknownsAndStableJSON`, `TestJobStatsUnknownJobIsNotFound`, `TestJobStatsRetryBreakdownKeepsUnknowns` | Proyección desde journal, intentos, lote y step records; los no medidos salen `null` en JSON (nunca 0), el JSON es estable y no lleva prompt/output; un detalle de reintento truncado queda desconocido. |
| S2 Identidad del intento | `TestJobStatsProjectsAttemptsCausesUnknownsAndStableJSON`, `TestJobAttemptsAndEventDetailCommands` | `attempt_id`, número y `lease_generation` estables en stats y en CLI; proveedor/modelo/worker no registrados se muestran como `unknown`. |
| S3 Tokens/coste medidos y atribución | `TestJobStatsAttributesMeasuredUsageByAttemptAndJobTotal`, `TestJobStatsMarksOverlappingAttemptWindowsAmbiguous` | Solo se suman pasos medidos; un cero medido no es desconocido; un payload corrupto se omite; el solape de ventanas marca el intento ambiguo y no reparte ni duplica; el total del Job sale del linaje. |
| S4 Exposición CLI sin servicio nuevo | `TestJobAttemptsAndEventDetailCommands`, `TestJobEventsCommandPaginatesJSONWithoutJobContent` | `job attempts` en texto y JSON, `detail` visible en el texto de `job events`, JSON de eventos intacto y paginado. |
| S5 Saneamiento | `TestNormalizeSpanSanitizesAttributes`, `TestSanitizeAndTruncate` | `attributes_json` se valida como objeto y cada valor string se redacta y acota como `input_text`/`output_text`; JSON inválido o no objeto → `{}`; los secretos conocidos no sobreviven. |
| S6 Retención manual | `TestPruneJobsDryRunApplyAndProtections`, `TestPruneJobsRacesClaimOnTwoConnections`, `TestJobPruneCommandDryRunApplyAndRequiredCutoff` | El dry-run no muta; `--apply` borra solo historia terminal anterior al corte; protege Jobs abiertos, filas de grupo, padres del ledger de lotes y grupos abiertos; conserva el ledger y los resultados sellados; es idempotente; no pierde una carrera con un claim en dos conexiones. |
| S7 Presupuestos partidos | Sin prueba de enforcement por diseño; la medición queda cubierta por S3 | ADR 0036 §7: JOB-12 solo mide y reporta; la parada dura sobre uso desconocido es una decisión de seguimiento. |
| S8 Compatibilidad y entrega | `go build ./...`, `go vet ./...`, `go test -race` de los paquetes tocados y `pdd pr-size` por WU | Sin migración (workspace v16); comandos existentes intactos por defecto; cada WU ≤600 líneas contra su base inmediata. |
| Documentación (WU5) | Revisión de `docs/pandorx/cli-configuracion-estado.md` y `README.md` | `job stats` (desconocido ≠ cero y ambigüedad de uso), `job attempts`, `detail` en `job events`, `job prune` y `trace prune` (dry-run por defecto, `--apply`, `--before` obligatorio y qué se protege). |

### 14.2 Tamaño por unidad (`pdd pr-size`)

| WU | Base → head | Medición |
|---|---|---|
| WU1 | `efc68cd` → `4dd53eb` | 598/600 |
| WU2 | `4dd53eb` → `d52f900` | 464/600 |
| WU3 | `d52f900` → `b557a76` | 496/600 |
| WU4 | `b557a76` → `e3b30f2` | 600/600 |
| WU5 | `e3b30f2` → HEAD | 201/600 |

### 14.3 Comandos ejecutados y resultados

- `go build ./...` → OK.
- `go vet ./...` → OK.
- `go test -race -count=1 ./internal/project/... ./internal/shared/platform/sqlite/ ./internal/orchestration/app/trace/ ./cmd/pandorx/` → PASS (todos los paquetes `ok`; `cmd/pandorx` 323.8s, `adapters/sqlite` 104.0s).
- Pruebas focalizadas del mapa (mismos paquetes, `-race`) → PASS (WU5).
- `go run ./cmd/pandorx pdd validate plan pdd/progress/job-observability-j12.md` → OK (7 secciones canónicas presentes y ordenadas); `--strict` → OK.

### 14.4 Decisiones tomadas

- La documentación entra como addendum marcado en el inventario histórico de CLI en vez de
  reescribir el snapshot de #14; el README gana un bloque corto dentro de Delegation.
- Los criterios de aceptación se toman de S1-S8 del ticket local porque #13 no fue accesible; no
  se inventa el cuerpo de la issue.
- `job stats --by` sigue fuera de alcance (ya aplazado en WU2 y WU3).
- Sin cambios de código de producción en WU5 salvo que la verificación encuentre un fallo real de
  la serie.

### 14.5 Pendientes conocidos

- `job stats --by attempt|provider|model|state|error` sin contrato probado.
- `lease_recovery_count` y `heartbeat_failure_count` siempre desconocidos hasta que exista una
  fuente durable (hoy solo hay proxy por lease expirado, auditoría G4).
- Enforcement de presupuestos de tokens/coste en una unidad de seguimiento (ADR 0036 §7).
- `trace prune` no ofrece `--json`, a diferencia de `job prune` (asimetría menor).
- Publicar los PRs apilados y cerrar #13 tras la revisión humana.
