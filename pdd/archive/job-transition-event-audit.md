# Plan: Auditoría durable de transiciones del Job

Status: done
Issue: [#87](https://github.com/yan2005dris-afk/pandorx-harness/issues/87)
Base: `origin/develop` antes del cambio en `05d05380c06b30c66ffa1aa269a52d86e564b3e2`; resultado integrado en `04b72a0c2be534887e0f991878d60c7d77e4ec15`
Prerequisite: #7 integrada y cerrada; PRs #86 y #88 mergeados.

## 1. Descripción y alcance

Dar a cada Job un historial durable, ordenado y consultable de sus transiciones, escrito atómicamente con la mutación protegida por CAS. Cubrir jobs agrupados y no agrupados sin romper el cursor ni los consumidores actuales del feed de grupos.

La inspección de `develop` revela cobertura parcial que debe preservarse:

- Los triggers `trg_delegation_group_job_insert` y `trg_delegation_group_job_state` insertan eventos `job_state` en `delegation_group_events` para jobs con `group_id`.
- `ListGroupEvents` lee ese feed durable. Los registros contienen el estado destino, lineage y cursor, pero no el estado anterior, actor, causa ni generación de lease.
- Los jobs sin grupo no quedan en ese feed. El trigger de estado ignora `running → running`, así que tampoco registra recuperación de lease.
- `run_flow.EventSink` es un stream de progreso y no sustituye el historial durable de Jobs.

**Decisión S2:** ampliar `delegation_group_events` como journal durable común. Se hará `group_id` nullable, se agregarán `from_state`, `actor`, `cause_code` y `lease_generation`, y `kind='job_state'` se conservará para los consumidores actuales. La tabla ya comparte cursor con los eventos PR y `ListGroupEvents` filtra por grupo; una consulta nueva leerá por `job_id`. Esto evita un segundo journal y una proyección duplicada. La migración reconstruye la tabla en una transacción, preserva cursor y registros, y deja los campos nuevos nulos en eventos legacy sin evidencia. Para que el primer PR apilado sea compatible por sí mismo, conserva los triggers; el segundo los elimina al mismo tiempo que activa el append explícito dentro de la transacción CAS.

No se añadirán estados, reintentos, cancelación, un bus en memoria ni eventos por heartbeat. No se guardarán prompts, respuestas, outputs, comandos, secretos ni texto libre de errores. La retención inicial será indefinida, sin borrado automático.

Tamaño observado: el cambio funcional completo superó el gate de 600 líneas y se dividió en dos PRs apilados, ambos compilables y bajo el límite.
Entrega completada: PR #89 (esquema/migración, 344 líneas de diff) y PR #90 (writers, consulta y CLI, 556 líneas de diff). Ambos se integraron en `develop`; #87 quedó cerrada.

## 2. Dependencias previas

- Issue #7 cerrada; PR #86 integra la política de transiciones y PR #88 corrigió el artefacto PDD.
- Base: `origin/develop` en `05d05380c06b30c66ffa1aa269a52d86e564b3e2`.
- Reutilizar los CAS, owner, `lease_generation`, vigencia del lease y estados de [la máquina de Jobs](https://github.com/yan2005dris-afk/pandorx-harness/pull/86).
- Reutilizar `delegation_group_events`, `ListGroupEvents` y sus cursores; la tabla también servirá como journal consultable por Job.
- Corregir durante S1 la descripción del PDD de #7 que atribuía al feed existente solo eventos de publicación de PR. La #87 sigue siendo válida: actualmente no hay historial general, enriquecido y consultable por Job.
- Plan aprobado y modo acordado: implementación directa en el orquestador.

## 3. Specs numeradas

- **S1 — Inventario y cobertura actual:** enumerar los escritores `Enqueue`, `Claim`/recuperación, `Complete`, `Fail`, `FailProvider`, `ExpireClaimed`, `Expire`, `Skip`, pausas, reanudaciones y `ResolveSuspendedJob`; registrar CAS, actor, lease, campos y eventos. Mapear los triggers, consumidores de grupos, stream de lineage y migraciones actuales. Documentar la cobertura parcial y la diferencia de los eventos legacy.
- **S2 — Contrato y almacenamiento:** definir eventos de alta, claim, lease recuperado, done, failed, expired, skipped, needs-input, awaiting-review, respuesta/checkpoint reanudado y resolución suspendida. Cada evento nuevo incluye cursor ordenable, `job_id`, tipo, estado anterior/nuevo, categoría de actor (`system`, `worker`, `human`, `child_checkpoint`, `admin`), código de causa enumerado, `lease_generation`, lineage opcional y timestamp UTC. El actor no contiene identidad personal; la causa no contiene texto libre. Se amplía `delegation_group_events`, se conserva `kind='job_state'` y `group_id` pasa a ser nullable.
- **S3 — Append atómico:** realizar el CAS existente y el append del evento en una única transacción SQLite. Un CAS sin filas afectadas no registra evento. Si falla el append, revertir la mutación del Job. En `Claim`, leer el candidato fuera de la transacción; dentro de la transacción ejecutar el UPDATE CAS como primera operación y escribir evento solo para el ganador, evitando el snapshot obsoleto que el código actual evita deliberadamente. Mantener `Enqueue` dentro de su transacción existente.
- **S4 — Cobertura de lifecycle:** registrar la creación queued, claim queued→running, recuperación running→running con nueva generación, terminales, pausas, expiración queued, respuestas humanas, checkpoint hijo y resoluciones administrativas. No crear eventos para heartbeats ni CAS rechazados. Si `ResolveSuspendedJob` acepta una resolución que conserva `awaiting_review_approval`, guardar el evento de resolución aunque origen y destino coincidan.
- **S5 — Consulta:** añadir un método de aplicación/repositorio paginado por Job y cursor ascendente. Exponer `pandorx job events <job_id> [--after N] [--limit N] [--json]` como comando de solo lectura; no incluir contenido sensible del Job.
- **S6 — Compatibilidad y verificación:** abrir DBs creadas antes del cambio y conservar cursor, eventos `job_state` existentes, eventos `pr_published` y resultados de `ListGroupEvents`. Probar cada escritor, transición fallida, rollback por error de append, carrera de dos conexiones, recovery running→running, paginación y redacción de datos sensibles.

## 4. Contrato de entrada

- Entrada al journal: resultado de una mutación autorizada, estado anterior/nuevo, clase de actor, causa enumerada, Job y lease vigente cuando aplique.
- `Enqueue` produce un evento de creación con estado anterior nulo; los eventos legacy conservan nulos donde no existe evidencia para reconstruir campos históricos.
- La recuperación requiere el `lease_generation` nuevo y se distingue de un claim queued→running aunque ambos asignen un worker.
- Heartbeat solo renueva lease y queda fuera del contrato de eventos.
- La consulta acepta `job_id`, cursor exclusivo `after_cursor` y límite acotado; no permite filtrar por texto sensible.

## 5. Contrato de salida

- Una operación aceptada produce exactamente un evento durable correspondiente dentro de la misma transacción.
- Rechazo de autorización/CAS o carrera perdida: estado y journal sin cambios.
- Error al persistir el evento: rollback completo de estado y campos asociados.
- Dos conexiones concurrentes incompatibles: un solo ganador y un único evento de éxito.
- La consulta devuelve eventos por cursor ascendente, con campos legacy desconocidos nulos y paginación reanudable.
- Jobs sin eventos devuelven una colección vacía; la salida CLI no presenta prompts, respuestas, outputs ni errores libres.

## 6. Seguridad y resiliencia

- Conservar fencing y predicados CAS de #7/#86; un evento no sustituye la autoridad del lease.
- Persistir categorías y códigos de causa estables, nunca `question`, `user_answer`, `output`, `task`, `error` libre ni secretos de proveedores.
- Usar cursor SQLite monotónico para orden; el timestamp UTC es informativo.
- Retener eventos indefinidamente inicialmente y documentar volumen/crecimiento; no implementar una tarea de limpieza en esta unidad.
- Mantener el feed de grupos y los eventos de PR compatibles, sin duplicar el journal canónico.
- **Plan de pruebas destructivas:** toda carrera, rollback, lock contention, fallo inducido de append y prueba de migración usa únicamente DB efímera bajo `t.TempDir`. Nunca apuntar a la base real ni a worktrees del usuario. Inyectar el fallo de append y verificar que permanecen estado y campos previos y no aparece evento; ejecutar dos conexiones SQLite independientes con barrera para comprobar un solo CAS ganador.
- Verificar migración sobre una copia temporal de un esquema anterior; no ejecutar migraciones destructivas contra datos reales.

## 7. Archivos afectados

- `internal/shared/platform/sqlite/schema_workspace.go` y `internal/shared/platform/sqlite/engine.go`: esquema/migración idempotente, reconstrucción transaccional y compatibilidad de DB anterior.
- `internal/project/domain/`: contrato tipado del evento y categorías/códigos.
- `internal/project/adapters/sqlite/`: append atómico, consulta por Job y compatibilidad del feed de grupo.
- `internal/project/app/delegate_jobs/`: puerto/caso de uso de consulta de eventos.
- `cmd/pandorx/`: subcomando de solo lectura `job events` y pruebas CLI.
- `pdd/review/job-state-machine.md`: corrección de la observación de eventos de grupo existentes.
- `pdd/tasks/job-transition-event-audit.md` e issue #87: decisión, límites, evidencias y seguimiento.

Plan aprobado por el usuario; se eligió ejecución directa en el orquestador. Ambos PRs apilados se integraron: #89 en `8a92107` y #90 en `04b72a0`. Los dos gates de tamaño pasaron. Los CI completos de #89 y #90 pasaron, incluidos tests, fuzz, vet, release config y builds Ubuntu/macOS/Windows.

Desviación de implementación: `ListJobEvents` quedó en el adaptador SQLite concreto y el comando CLI lo consume directamente, siguiendo el patrón existente de `job children`. No se amplió `JobRepository`, porque otras implementaciones y fakes no ofrecen historial durable. Si el runtime incorpora un puerto de consultas separado, esta lectura puede moverse a `internal/project/app/delegate_jobs` en una tarea posterior.

## 9. Memoria y procedencia

- Búsqueda ejecutada: `pandorx memory search "durable job transition events SQLite event stream"` desde la raíz del proyecto.
- Resultado: 5 coincidencias; ninguna contiene una decisión aprobada relevante para el journal de transiciones. No se usan propuestas como decisiones.
- Evidencia local de la cobertura parcial: `internal/shared/platform/sqlite/schema_workspace.go` (triggers de jobs agrupados), `internal/project/adapters/sqlite/delegate_job_group_repository_sqlite.go` (`ListGroupEvents`) e `internal/orchestration/app/run_flow/event_sink.go` (stream de progreso no durable).
- Implementación: esquema workspace v6, migración transaccional de `delegation_group_events`, append en la misma transacción CAS para todas las escrituras de estado, consulta `ListJobEvents` y `pandorx job events` en modo SQLite read-only. El v5 intermedio mantiene triggers para compatibilidad entre PRs; v6 los retira.
- Evidencia de pruebas: tests de SQLite y CLI, rollback por fallo de append, carrera de dos conexiones, paginación/redacción, `go test -race`, `go vet`, `make fmt-check` y compilación `CGO_ENABLED=0 go test ./... -run '^$'` pasaron. La suite completa local no terminó.
- CI #89: run 48693644941; CI #90: run 48695722618. Ambos pasaron tests/fuzz, lint/vet, configuración de release y builds Ubuntu/macOS/Windows. Los gates de tamaño también pasaron.
- Memoria confirmada: `journal-durable-de-transiciones-de-jobs`, estado `approved`, categoría `project`; verificada con `pandorx memory search "delegation_group_events global cursor lease_generation CAS transition jobs"`.
