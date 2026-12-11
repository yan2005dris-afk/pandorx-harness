# Plan: Inventariar precedencia de concurrencia y configuración (A05)

Status: review

## 1. Descripción y alcance
Inventariar precedencia de concurrencia y configuración (A05)

Tamaño estimado: S (~10-50 líneas).
Estrategia de entrega: Un PR a develop, con inventario en evidencia PDD y pruebas de caracterización que completen únicamente huecos confirmados; sin cambios de comportamiento ni duplicación de la extracción A06 (#32/#96).

## 2. Dependencias previas
- A01 (#27) completada
- A04 (#30) completada
- Inspeccionar A06 (#32), integrada por PR #96, como estado actual de develop

## 3. Specs numeradas
- **S1**: Inventariar precedencia de concurrencia del worker — Construir una tabla verificada de --concurrency, PANDORX_WORKER_CONCURRENCY, default 5 y precedencia: auto/ausente toma el techo del entorno; número explícito prevalece y solo se limita al mínimo 1; entorno inválido/no positivo conserva el default. Reutilizar ResolveWorkerConcurrency de A06.
- **S2**: Caracterizar admisión y límites locales — Registrar PANDORX_WORKER_MIN_FREE_MB y default 2048 MiB, validación y conducta del admission gate; distinguir techo de slots, reserva de memoria, --max-queued, --lease y --queue-ttl. Describir el fallback cuando la medición de memoria no está disponible y el alcance por proceso.
- **S3**: Caracterizar autoarranque y escalado por cola — Probar/documentar --once y el WorkerSpawnerExec: PANDORX_NO_AUTOSTART=1, queue vacía, techo aplicado a trabajos encolados, throttle de 10s y cuándo permite iniciar capacidad adicional. No inferir un límite global entre procesos.
- **S4**: Registrar matriz, divergencias y evidencia — Agregar al PDD una matriz de valores efectivos, pruebas existentes/nuevas, resultados, límites por proceso/plataforma y preguntas que pertenecen a A11 (#37); conservar hallazgos con evidencia verificable.

## 4. Contrato de entrada
Comportamiento de `pandorx worker` y WorkerSpawnerExec en develop actualizado después de A06 (#32/#96), incluidos flags, variables de entorno y defaults visibles en código y pruebas.

## 5. Contrato de salida
Matriz verificable de precedencia, límites y escalado, junto con pruebas enfocadas a huecos confirmados. Sin cambios de producción, flags, defaults, precedencia ni configuración global compartida.

## 6. Seguridad y resiliencia
No se ejecutan workers reales ni proveedores. Usar t.Setenv, t.TempDir y fakes/stubs; no leer ni mutar la base real ni datos de usuario. Mantener separada la evaluación multiproceso exhaustiva de A11 (#37).
- Destructive Testing Plan:
  Las pruebas usan únicamente entorno restaurado por t.Setenv, filesystem efímero de t.TempDir y procesos simulados; no requieren operaciones destructivas sobre datos reales.

## 7. Archivos afectados
- `cmd/pandorx/worker_admission_test.go`
- `cmd/pandorx/worker_cmd_test.go`
- `internal/orchestration/app/delegate/worker_concurrency_test.go`
- `internal/orchestration/adapters/process/worker_spawner_test.go`
- `pdd/progress/inventory-worker-config-a05.md`

## 8. Evidencia y resultados

### 8.1 Auditoría de precedencia y matriz observada

La auditoría se hizo sobre `develop` actualizado en `a529a4c8343209d8f373b4fda57bf9828e40de25` (HEAD y `develop` coinciden); incluye la extracción A06 de `ResolveWorkerConcurrency` ya integrada. La tabla distingue configuración del worker CLI de la que usa el spawner:

| Spec | Ajuste | Valor y precedencia comprobados | Evidencia |
|---|---|---|---|
| S1 | `--concurrency` | Default `auto`; ausente/cadena vacía y `auto` consultan `PANDORX_WORKER_CONCURRENCY`. Un entero positivo explícito prevalece sobre el entorno; valores explícitos menores que 1 se limitan a 1. Un flag no numérico que no sea `auto` da error. | `cmd/pandorx/worker_cmd.go:126`; `internal/orchestration/app/delegate/worker_concurrency.go`; `TestResolveWorkerConcurrency` en ambos paquetes. |
| S1 | `PANDORX_WORKER_CONCURRENCY` | Techo automático default 5; entero positivo reemplaza el default; vacío, inválido, cero o negativo conserva 5. El entero explícito de `--concurrency` no se limita por este techo. | `WorkerConcurrencyCeiling` y pruebas de resolución; caso negativo agregado a `worker_concurrency_test.go`. |
| S2 | `PANDORX_WORKER_MIN_FREE_MB` y admission gate | Default 2048 MiB; acepta entero no negativo en MiB (0 desactiva la reserva); inválido/negativo conserva el default. Con cero trabajos ejecutándose, admite uno aunque la memoria sea baja; si ya corre trabajo, retiene nuevas admisiones hasta que la memoria libre alcance la reserva. Error/medición no disponible permite continuar bajo el techo de slots; no interrumpe trabajos activos. El lector usa `MemAvailable` de `/proc/meminfo` (Linux). | `worker_admission.go`; nuevos casos `TestMinFreeMemBytes`; `TestAdmissionGate` y `TestParseMemAvailable`. |
| S2 | `--max-queued` | Default 0 = sin límite configurado. Un valor positivo se pasa a la composición y el servicio compara `CountQueued` con el máximo antes de aceptar una nueva delegación background: conteo igual o superior rechaza; conteo inferior permite encolar. El test también confirma que 0 es ilimitado. Es distinto del número de slots y de la reserva de memoria. No se caracteriza como límite de concurrencia multiproceso ni se afirma atomicidad global de esta comparación. | `worker_cmd.go:72,127`; `delegation_composition.go:45-46,151`; `delegate/service.go:234-238`; `TestWorkerConfigFlagDefaults`; `TestServiceExecuteEnforcesMaxQueuedLimit`. |
| S2 | `--lease` | Default 30m; valor cero/negativo se normaliza a 30m en el worker. Se entrega como TTL de claim/ejecución; no limita antigüedad de cola. | `worker_cmd.go:111-117,128`; `TestWorkerConfigFlagDefaults` verifica default 30m. |
| S2 | `--queue-ttl` | Default 30m; 0 deshabilita expiración de cola. Se configura en `delegate_jobs.Service`; al reclamar, expira trabajos queued cuya espera supera el TTL, usando `queued_at` y `created_at` como fallback legacy. No sustituye el lease de trabajo running. | `worker_cmd.go:90,129`; `internal/project/app/delegate_jobs/service.go:11-12,38-42,75-90`; `TestWorkerConfigFlagDefaults` verifica default 30m. |
| S3 | `--once` / `PANDORX_NO_AUTOSTART` | `--once` default false y drena la cola antes de salir; el spawner lanza `worker --once`. `EnsureRunner` no inicia proceso si queue=0 o si `PANDORX_NO_AUTOSTART` es exactamente `1`. | `worker_cmd.go:125`; `worker_spawner.go:54-65`; `TestWorkerConfigFlagDefaults` y `TestWorkerSpawnerExecTable`. |
| S3 | WorkerSpawnerExec y throttle | Para queue positiva, el spawner resuelve el techo automático (default 5 o entorno positivo); no reduce ese valor al número de trabajos en cola. Antes de 10s, si queued no excede la concurrencia del último worker, suprime otro start; si la excede, permite capacidad adicional. Al alcanzar 10s vuelve a permitir start. `starting`, marcas de tiempo y techo son estado en memoria de esta instancia/proceso. | `worker_spawner.go:58-115`; `TestWorkerSpawnerExecConcurrency` y tabla con queue vacía, techo, `--once`, `NO_AUTOSTART`, throttle y burst. |

### 8.2 Divergencias y límites

- El camino de `pandorx worker` acepta una concurrencia fija explícita que prevalece sobre el techo del entorno; el camino de `WorkerSpawnerExec` solicita `ScaleToQueue` y entrega el techo automático como `--concurrency`. Para queue positiva puede entregar 5 slots aun si solo hay un trabajo en cola; el número de jobs efectivamente ejecutados sigue condicionado por la cola y el admission gate.
- El techo de slots, el contador/reserva del admission gate y el throttle/marcador del spawner viven en cada proceso/instancia. No se afirma ni se prueba un máximo global entre procesos. `--max-queued` inspecciona el conteo del job store, pero esta caracterización no evalúa carreras de admisión con procesos separados.
- La lectura de memoria depende de `/proc/meminfo`; cuando no puede medirse, el comportamiento actual permite admisión y queda vigente solo el techo local de slots. No se probaron plataformas no Linux ni proveedores/workers reales.
- La evaluación multiproceso y los límites coordinados pertenecen a A11 (#37); no se incluyen en esta entrega.
- Brecha completada: faltaban pruebas directas del parseo/default de `PANDORX_WORKER_MIN_FREE_MB`, la conducta del gate con reserva cero, defaults del conjunto de flags worker y el caso de entorno de concurrencia negativo. Se reutilizan las tablas existentes de A06 y del spawner para los demás casos, sin duplicarlas ni cambiar producción.

### 8.3 Reporte de verificación

Cada registro indica un único estado (`passed`, `failed`, `not_run` o `inconclusive`). No hay enlaces de CI/artifact para las ejecuciones locales; se conserva la salida observada inline.

| Check | Specs | Requerido | Comando / CI job | Estado | Código / resultado y salida observada | Enlace a salida |
|---|---|---:|---|---|---|---|
| V1 | S1, S2 | Sí | `go test ./cmd/pandorx -run '^(TestResolveWorkerConcurrency|TestMinFreeMemBytes|TestAdmissionGate|TestParseMemAvailable|TestWorkerConfigFlagDefaults)$'` | passed | exit 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx (cached)` | No disponible; ejecución local. |
| V2 | S1 | Sí | `go test ./internal/orchestration/app/delegate -run '^TestResolveWorkerConcurrency$'` | passed | exit 0; `ok github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate 0.004s` | No disponible; ejecución local. |
| V3 | S3 | Sí | `go test ./internal/orchestration/adapters/process -run '^(TestWorkerSpawnerExecConcurrency|TestWorkerSpawnerExecTable)$'` | passed | exit 0; `ok github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/process (cached)` | No disponible; ejecución local. |
| V4 | S1–S4 | Sí | `gofmt -l cmd/pandorx/worker_admission_test.go cmd/pandorx/worker_cmd_test.go internal/orchestration/app/delegate/worker_concurrency_test.go` | passed | exit 0; salida vacía (ningún archivo pendiente de formato). | No disponible; ejecución local. |
| V5 | S1–S3 | No (exploratorio; paquete completo fuera del conjunto dirigido) | `go test ./cmd/pandorx ./internal/orchestration/app/delegate ./internal/orchestration/adapters/process` | failed | exit 1 antes de los cambios de pruebas; la suite completa de `cmd/pandorx` contiene casos que intentan invocar `pandorx delegate` y el contexto de agente los bloquea con `delegated role "implementer" cannot run this command; send any request for additional work to the parent orchestrator`. Los paquetes delegate y process devolvieron `ok`. | No disponible; ejecución local. |
| V6 | S1–S4 | Sí | `git diff --stat develop && git diff --numstat develop && git status --short` | passed | exit 0; snapshot inicial del implementer antes del follow-up de `--max-queued`: 5 archivos rastreados, 161 inserciones y 0 eliminaciones. El total final se registra en V13. Incluye el scaffold PDD que ya estaba staged y excluye `AGENTS.md` sin seguimiento. | No disponible; ejecución local. |
| V7 | S1–S4 | No | Job CI | not_run | No se lanzó un job CI; la validación solicitada se ejecutó localmente con pruebas dirigidas. | No aplica. |
| V8 | S1–S4 | No (auxiliar) | `git diff --check develop && git diff --name-only develop && git status --short` | passed | exit 0; sin errores whitespace; cinco paths rastreados (los mismos de V6); sin archivos de producción modificados. | No disponible; ejecución local. |
| V9 | S2 | Sí | `go test ./internal/orchestration/app/delegate -run '^TestServiceExecuteEnforcesMaxQueuedLimit$' -count=1` | passed | exit 0; `ok github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate 0.004s`; cubre conteo igual/superior al máximo, inferior al máximo y máximo 0. | No disponible; ejecución local. |
| V10 | S2 | Sí | `go test ./internal/orchestration/app/delegate` | passed | exit 0; `ok github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate 0.008s`. | No disponible; ejecución local. |
| V11 | S2 | Sí | `gofmt -l internal/orchestration/app/delegate/service_test.go` | passed | exit 0; salida vacía (archivo formateado). | No disponible; ejecución local. |
| V12 | S2 | Sí | `git diff --check develop` | passed | exit 0; stdout vacío, sin errores whitespace. | No disponible; ejecución local. |
| V13 | S2 | Sí | `git diff --stat develop && git diff --numstat develop` | passed | exit 0 antes de registrar la revisión manual; 6 archivos y 238 inserciones. El diff final tras agregar esta sección de revisión es 245 inserciones: 29/0 `worker_admission_test.go`, 25/0 `worker_cmd_test.go`, 72/0 `service_test.go`, 1/0 `worker_concurrency_test.go`, 90/0 PDD review, 28/0 PDD task. 245 líneas, bajo el límite de 600. | No disponible; ejecución local. |

## 9. Revisión manual

- Revisé el diff de pruebas y evidencia contra `develop`; no hay cambios de producción. `TestServiceExecuteEnforcesMaxQueuedLimit` usa el fake `capacityJobs` y comprueba rechazo al alcanzar/superar el máximo, aceptación por debajo y `0` ilimitado, junto con el número de llamadas a `Enqueue`.
- Verificación independiente: `go test ./internal/orchestration/app/delegate` pasó (`ok ... 0.008s`; una repetición posterior usó caché y también pasó). `git diff --check develop` pasó; diff final 245/600 líneas.
- Corregí la lectura de V6 como snapshot inicial: el tamaño final tras el follow-up está registrado en V13.
- Hallazgos manuales abiertos: ninguno. Revisión automática: pendiente de aprobación humana; un intento anterior del flujo de corrección no transmitió el feedback (llegó como `{{reviewer_feedback}}`) y la lente OpenCode terminó con HTTP 429, sin veredicto. El follow-up de código se ejecutó en el linaje `282445c006ec7e9c`, actualmente `awaiting_review_approval`.
