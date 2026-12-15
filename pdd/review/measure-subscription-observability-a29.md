# Review — measure-subscription-observability-a29

Status: review

## Dictamen

approved

La revisión manual no encontró defectos bloqueantes dentro del alcance aprobado. Los valores de rendimiento quedan documentados como una muestra descriptiva del host, no como garantías.

## Specs

- S1 ✅ — Se mapearon fuentes de eventos, estado, broker, espera grupal y telemetry, y sus límites.
- S2 ✅ — Se midió commit a recepción en 50 transiciones sintéticas con offsets de fase distribuidos.
- S3 ✅ — Se contaron operaciones SQL por poll y se midió heap retenido de 0 a 8 suscriptores.
- S4 ✅ — Se documentaron límites, método, incertidumbres y la relación con la issue #13.

## Verificación observada

- `go test ./cmd/pandorx -run 'TestJobSubscription(PollQueryCount|ObservabilityReport)$' -count=1 -v` → PASS; p50 48.52 ms, p95 93.77 ms, p99 98.67 ms; 4 consultas instrumentadas más `select 1` de Ping; heap delta 0/8112/29032/54408/131064 B para 0/1/2/4/8 suscriptores.
- `go test ./cmd/pandorx -run 'TestJob(Stdio|Subscription)' -count=1` → PASS en 8.082 s.
- `pandorx pdd validate plan pdd/progress/measure-subscription-observability-a29.md --strict` y `git diff --cached --check` → PASS.
- `go test ./cmd/pandorx` no emitió salida durante más de un minuto; se interrumpió y no se considera completado.

## 1. Descripción y alcance
[A29] Medir observabilidad de la suscripción

Issue: [#55](https://github.com/yan2005dris-afk/pandorx-harness/issues/55). Base de caracterización: `origin/develop` `cbe87fb2299d22e3177b9be81839bd7f973dc452` (incluye PR #145).

Tamaño estimado: S (~150-350 líneas).
Estrategia de entrega: Un PR de caracterización contra develop, objetivo hasta 400 líneas y máximo 600.

## 2. Dependencias previas
- Issue #46 (A20) está cerrada: consulta durable de eventos por cursor.
- Issue #49 (A23) está cerrada: recuperación y comportamiento de clientes lentos.
- Issue #13 sigue abierta y es el seguimiento más amplio de métricas por Job/intento; A29 debe aportar evidencia y enlazar los hallazgos, no duplicarla.

## 3. Specs numeradas
- **S1**: Caracterizar observabilidad ya existente — Auditar el broker y cliente de suscripción, el polling del dispatcher A25, el registro durable SQLite, job wait/status --watch, group wait y telemetry. Distinguir eventos durables, snapshots de actividad y spans/telemetría de proveedor; citar productores, consumidores, límites y pruebas.
- **S2**: Medir latencia commit a entrega — Con Jobs sintéticos y broker local, medir desde el retorno de una transición SQLite confirmada hasta que el consumidor recibe su evento. Reportar metodología, calentamiento, muestras, p50/p95/p99, SO, Go, SQLite y límites; no convertir el resultado en umbral de CI.
- **S3**: Cuantificar consultas y memoria por suscriptor — Registrar el número lógico de lecturas de eventos por suscriptor activo y medir heap retenido incremental con 1, 2, 4 y 8 suscriptores inactivos/despiertos tras calentamiento y GC. Separar hechos derivados del código de valores observados; distinguir heap Go de memoria total del proceso y buffers del kernel.
- **S4**: Documentar límites y relación con JOB-12 — Comparar los resultados con límites reales de conexiones, intervalo de polling, tamaño de lote, timeout/frame y cursores. Enlazar issue #13 y proponer follow-ups solo si la evidencia identifica un hueco; no inventar métricas de proveedor ni afirmar que A29 resuelve #13.

## 4. Contrato de entrada
Repositorio en develop actualizado; broker y cursor A28 disponibles; issue #55 y su dependencia cerrada #46/#49 verificadas.

## 5. Contrato de salida
Un benchmark/test de caracterización reproducible con recursos SQLite/Jobs bajo t.TempDir y un informe documentado con metodología, resultados, límites y enlace a #13. Sin cambiar comportamiento, protocolo, esquema, configuración, UI o telemetry de producción.

El intervalo observado en `job_stdio.go` es 100 ms y el broker compartido limita a 8 conexiones. El contador de consultas distinguirá (a) un sondeo lógico del feed por ticker por suscriptor activo y (b) las sentencias SQLite que abre cada sondeo, incluyendo `OpenReadOnly`, sus consultas de inspección de esquema y `ListJobEvents`. En el esquema actual el código sugiere como mínimo un `Ping`, las comprobaciones de existencia/versión y una lectura de eventos por tick; se contrastará el número exacto con la ejecución antes de reportar un total. No introducir hooks globales ni seams de producción solo para medir; si el conteo físico no se puede verificar aisladamente, marcarlo como límite y proponer seguimiento.

La memoria por suscriptor se reportará como cambio de heap Go retenido tras calentar, estabilizar conexiones y forzar GC, comparando 0/1/2/4/8 clientes sintéticos. No se presentará ese valor como RSS ni incluirá buffers del kernel; cualquier diferencia de proceso se reportará por separado solo si el entorno permite medirla de forma reproducible. Las métricas de latencia se medirán desde el retorno de la transición ya confirmada hasta la recepción en el consumer y se presentarán como distribución, no como garantía o gate dependiente de la máquina.

## 6. Seguridad y resiliencia
No leer ni escribir la base real del proyecto, no usar proveedores ni enviar telemetría externa. Los benchmarks son de caracterización, no guardas de rendimiento sensibles al host.
- Destructive Testing Plan:
  No se requieren pruebas destructivas. Crear y eliminar únicamente bases, Jobs, sockets y cursores sintéticos dentro de t.TempDir; no tocar bases de usuario.

## 7. Archivos afectados
- `cmd/pandorx/job_subscription_observability_test.go`
- `docs/architecture/job-subscription-observability-a29.md`
- `pdd/tasks/measure-subscription-observability-a29.md`
- `pdd/review/measure-subscription-observability-a29.md`

Lectura para caracterización, sin modificar estos productores/consumidores: `cmd/pandorx/job_stdio.go`, `cmd/pandorx/job_subscription_broker.go`, `cmd/pandorx/job_group_wait.go`, `cmd/pandorx/job_events.go`, `internal/project/adapters/sqlite/delegate_job_events_sqlite.go`, `internal/shared/platform/sqlite/engine.go`, y `internal/orchestration/app/telemetry/service.go`.

Dependencia técnica para la medición aislada del driver: [modernc.org/sqlite v1.61.1](https://pkg.go.dev/modernc.org/sqlite@v1.61.1#NewConnector). Se usó un `Connector` envuelto en el test, sin registrar hooks globales ni cambiar la ruta de producción.

## 8. Evidencia verificable

- Ejecución directa en el worktree `plan/measure-subscription-observability-a29`, basado en `develop` con PR #145 (`cbe87fb`). No se modificó el checkout principal ni código de producción.
- `go test ./cmd/pandorx -run 'TestJobSubscription(PollQueryCount|ObservabilityReport)$' -count=1 -v`: pasó; n=50, p50 48.52 ms, p95 93.77 ms, p99 98.67 ms; 4 llamadas SQL interceptadas más `select 1` de Ping; heap delta para 0/1/2/4/8 suscriptores: 0/8112/29032/54408/131064 B.
- `go test ./cmd/pandorx -run 'TestJob(Stdio|Subscription)' -count=1`: pasó en 8.082 s, incluyendo las pruebas existentes de STDIO y las de A29.
- `pandorx pdd validate plan pdd/progress/measure-subscription-observability-a29.md --strict`: pasó antes de mover el plan a review. `git diff --cached --check` pasó tras quitar espacios finales del documento.
- `go test ./cmd/pandorx` no terminó en más de un minuto sin emitir salida y fue interrumpido; no se considera una ejecución aprobada. La validación dirigida anterior sí pasó.
- La evidencia completa, el método y las limitaciones están en `docs/architecture/job-subscription-observability-a29.md`.
