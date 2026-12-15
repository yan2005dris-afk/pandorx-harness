# Review — evaluate-worker-pipeline-a30

Status: review

## Specs

- S1 ✅ — Se documentó el flujo actual de Pool, admisión local, CAS/SQLite, heartbeat y finalización.
- S2 ✅ — La prueba temporal mide concurrencias 1/2/4/8, claims únicos, máximo activo, latencia y errores visibles.
- S3 ✅ — La comparación con #14 se mantiene estructural; no atribuye resultados a código inexistente.
- S4 ✅ — Se recomienda mantener #14 abierta y exigir carga/objetivo cuantificable antes de un prototipo.

## Verificación observada

- Suite workerpool, prueba dirigida con `-race`, `go vet`, `git diff --check` y validación del PDD ejecutadas localmente.
- CI pendiente en el PR #147; no se ejecutó CI localmente.

## 1. Descripción y alcance
[A30] Evaluar la contención del worker actual y comparar los resultados con la propuesta de pipeline con canales de #14. El objetivo es decidir si la complejidad propuesta responde a un problema medido.

Tamaño estimado: S (~150-300 líneas).
Estrategia de entrega: Un PR de caracterización, prueba temporal e informe a `develop`; objetivo hasta 400 líneas y máximo 600.

No implementar el pipeline ni cambiar el worker por defecto en A30. Se puede concluir que hace falta una nueva tarea experimental si la evidencia demuestra una necesidad; cualquier implementación posterior requiere su propio PDD aprobado.

## 2. Dependencias previas
- A11 (#37) cerrada: evidencia multiproceso ya integrada; dos procesos con concurrency=2 alcanzaron máximo agregado 4, reclamaron 8 Jobs únicos y reportaron latencias de Claim. Reutilizar su resultado y no repetirlo como si midiera la contención dentro de un solo proceso.
- A29 (#55) cerrada por PR #146: secuencia desbloqueada; sus mediciones de suscripción no se atribuyen al worker.
- #14 permanece abierta como propuesta, no como arquitectura aprobada. No cerrar ni reescribir su alcance.
- Base de caracterización: `develop` en `ee039158c22638bcc12cd15d9de774301d6254c0` (merge de PR #146).

## 3. Specs numeradas
- **S1**: Mapear el worker existente — Auditar `workerpool.Pool` en modos `Drain` y `Serve`, `Admission`, `admissionGate`, claim SQLite/CAS y reintentos busy/locked, mutaciones durables y heartbeat. Registrar quién reclama, ejecuta y escribe; identificar qué es por proceso y qué conserva coordinación entre procesos.
- **S2**: Medir contención dentro de un proceso — Añadir una prueba de caracterización con `workerpool.Pool`, repositorio SQLite real, base temporal y Jobs sintéticos. Comparar concurrencias 1/2/4/8 con carga y cantidad de Jobs fijas; sincronizar escrituras de heartbeat/finalización en el runner de prueba. Registrar claims únicos, máximo de ejecuciones simultáneas, latencia de Claim p50/p95, duración del ensayo y errores busy/locked observables. No imponer umbrales dependientes de máquina; describir que `Claim` reintenta internamente y que su latencia incluye esos reintentos.
- **S3**: Comparar diseños y costes — Contrastar mediciones y ownership actual con las piezas de #14: reclamador único/canal acotado, ejecutores, escritor único, semáforo por canal y `errgroup`. Separar efectos que el diseño podría tener dentro de un proceso de los que no puede cambiar entre procesos. Como el pipeline candidato no existe, declarar la comparación con él como estructural/cualitativa y no atribuirle una reducción medida de contención.
- **S4**: Decidir y registrar seguimiento — Documentar si la evidencia actual justifica un prototipo de #14 o si debe esperar a un presupuesto de concurrencia/contención concreto. Mantener el requisito de CAS SQLite, lease/fencing y eventos atómicos; no cerrar #14 ni implementar el pipeline por defecto.

## 4. Contrato de entrada
Base `develop` después del PR #146; `workerpool.Pool`, repositorio de Jobs SQLite y la evidencia empírica de A11 disponibles. No usar workers/proveedores reales ni la base del usuario.

## 5. Contrato de salida
Prueba aislada que caracteriza la contención y concurrencia observables del worker actual con SQLite temporal, e informe con inventario, resultados, comparación cualitativa de diseños, límites y decisión sobre el seguimiento #14. Sin cambios de producción, estado, esquema, contrato, leases ni semántica de ejecución.

## 6. Seguridad y resiliencia
Usar solo Jobs, bases de datos y directorios sintéticos bajo `t.TempDir`; limpiar goroutines y workers con contextos acotados. No invocar proveedores, ejecutar tareas reales ni abrir la base local de Pandorx. Las métricas son descriptivas y no gates de rendimiento.
- Destructive Testing Plan:
  No se requieren pruebas destructivas. El ensayo solo escribe y elimina una base SQLite sintética bajo `t.TempDir`.

## 7. Archivos afectados
- `internal/orchestration/app/workerpool/contention_characterization_test.go`
- `docs/architecture/worker-pipeline-channels-evaluation-a30.md`
- `pdd/tasks/evaluate-worker-pipeline-a30.md`
- `pdd/plan/evaluate-worker-pipeline-a30.md`

Lectura para caracterización, sin cambiar producción: `internal/orchestration/app/workerpool/pool.go`, `cmd/pandorx/worker_cmd.go`, `cmd/pandorx/worker_admission.go`, `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go`, `internal/project/adapters/sqlite/delegate_job_events_sqlite.go`, `internal/shared/platform/sqlite/engine.go`, `pdd/progress/evaluate-multiprocess-admission-a11.md` e issue #14.

## 8. Evidencia y decisión

S1: `Pool` usa un worker por slot y cada slot ejecuta Claim→Runner→Claim; la admisión es local al proceso. SQLite conserva CAS/lease generation, busy timeout y reintentos; heartbeat y finalización son escrituras bajo lease. Los canales propuestos no sustituyen coordinación SQLite entre procesos.

S2: `TestSQLiteWorkerContentionByConcurrency` usó SQLite temporal, 32 Jobs y concurrencias 1/2/4/8. En la ejecución registrada todos los Jobs se completaron una vez; máximo runners/admisión fue igual a 1/2/4/8; p95 Claim exitoso fue 0.506/1.112/3.654/23.340 ms; cero errores busy/locked devueltos. Véase `docs/architecture/worker-pipeline-channels-evaluation-a30.md` para p50, duración y método. Es una ejecución local descriptiva y no cuenta reintentos internos exitosos.

S3/S4: El p95 creció con concurrency bajo esta carga, pero #14 no está implementada y no se puede afirmar una mejora por canales. Mantener el worker actual y #14 abierta. Reconsiderar un prototipo cuando haya carga representativa y objetivo cuantificable de latencia/presupuesto; preservar CAS SQLite, leases/fencing y atomicidad de eventos. Sin cambios de producción.

| Specs | Required | State | Exact command | Exit/result and observed output | Output link |
|---|---:|---|---|---|---|
| S2 | yes | passed | `CGO_ENABLED=0 go test ./internal/orchestration/app/workerpool -run '^TestSQLiteWorkerContentionByConcurrency$' -count=1 -v` | 0; concurrency 1/2/4/8, 32 Jobs completados cada una; p95 0.506/1.112/3.654/23.340 ms; sin errores busy/locked devueltos. | `docs/architecture/worker-pipeline-channels-evaluation-a30.md` |
| S1/S2 | yes | passed | `CGO_ENABLED=0 go test ./internal/orchestration/app/workerpool -count=1` | 0; paquete workerpool PASS. | Inline |
| S2 | yes | passed | `go test -race ./internal/orchestration/app/workerpool -run '^TestSQLiteWorkerContentionByConcurrency$' -count=1` | 0; test PASS, sin race reportada. | Inline |
| S1/S3 | yes | passed | `go vet ./internal/orchestration/app/workerpool` | 0; sin hallazgos. | Inline |
| S1-S4 | yes | passed | `git diff --check` | 0; sin errores de whitespace. | Inline |
| S1-S4 | no | not_run | CI | No ejecutado desde el worktree local. | N/A |

## 9. Revisión y memoria

## Dictamen

approved

La revisión manual no encontró defectos bloqueantes dentro del alcance. El test usa recursos SQLite temporales, comprueba claims únicos y límite de concurrencia, y limpia el pool y la base temporal. El informe distingue resultados observados de la comparación estructural; no atribuye mejoras al pipeline no implementado. No hubo cambios de producción.

## Límites de la revisión

- La medición es una ejecución sintética local; no es un benchmark ni un gate de rendimiento.
- `Claim` no expone cuántos reintentos busy/locked terminaron correctamente; se observa su posible coste en la latencia.
- PR #147 abierto; gates de CI pendientes.

El PDD se movió a `review` con `pandorx pdd move evaluate-worker-pipeline-a30 review`. La decisión sobre #14 queda como evidencia para revisión humana; la issue permanece abierta.
