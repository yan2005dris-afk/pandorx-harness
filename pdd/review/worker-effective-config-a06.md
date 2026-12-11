# Plan: A06 Extraer resolución común de configuración del worker

Status: review

## 1. Descripción y alcance
A06 Extraer resolución común de configuración del worker

Tamaño estimado: M (~100-400 líneas).
Estrategia de entrega: Single Pull Request a `develop`, máximo 600 líneas frente a `develop`.

## 2. Dependencias previas
- GitHub #29–#31: completar/verificar las caracterizaciones previas; #32 depende directamente de #31.
- cmd/pandorx/worker_admission.go
- internal/orchestration/adapters/process/worker_spawner.go
- internal/orchestration/app/delegate/native_overflow.go

## 3. Specs numeradas
- **S1**: Resolución única de concurrencia efectiva — Extraer un resolver común para la configuración de concurrencia que hoy consumen worker, spawner y comprobación de saturación, manteniendo defaults, override PANDORX_WORKER_CONCURRENCY, auto, valor explícito, clamp y autoscaling por cantidad encolada.
- **S2**: Compatibilidad observada — Conservar argumentos del worker, valores por defecto, decisiones de admisión, comportamiento de saturación y mensajes/errores existentes en los caminos aprobados.
- **S3**: Evidencia de precedencia — Añadir pruebas de tabla que documenten precedencia de flag, entorno, default y cola, incluyendo entorno inválido, cero/negativo y valores límite; registrar comandos y resultados en el PDD.

## 4. Contrato de entrada
Configuración existente: --concurrency, PANDORX_WORKER_CONCURRENCY, valor por defecto 5 y cantidad queued usada por autoscaling del spawner.

## 5. Contrato de salida
Una API interna compartida que devuelve concurrencia efectiva para los consumidores aprobados, sin cambios de contrato CLI ni de comportamiento observable.

## 6. Seguridad y resiliencia
Cambio de resolución en memoria; sin acceso adicional a datos, filesystem ni procesos.
- Destructive Testing Plan:
  Las pruebas de integración de filesystem/procesos, si fueran necesarias, usarán sandbox temporal con t.TempDir(); no se tocarán worktrees ni bases reales.

## 7. Archivos afectados
- `cmd/pandorx/worker_admission.go`
- `cmd/pandorx/worker_admission_test.go`
- `internal/orchestration/adapters/process/worker_spawner.go`
- `internal/orchestration/adapters/process/worker_spawner_test.go`
- `internal/orchestration/app/delegate/native_overflow.go`
- `internal/orchestration/app/delegate/native_overflow_test.go`
- `internal/orchestration/app/delegate/worker_concurrency.go`
- `internal/orchestration/app/delegate/worker_concurrency_test.go`

## 8. Evidencia
- Línea base: `go test ./cmd/pandorx ./internal/orchestration/adapters/process ./internal/orchestration/app/delegate` no pudo iniciar dentro del sandbox porque `~/.cache/go-build` era de solo lectura. Repetido con permiso de escritura del host: pasó.
- Corrida final después de la extracción: `go test ./cmd/pandorx ./internal/orchestration/adapters/process ./internal/orchestration/app/delegate`: pasó (`cmd/pandorx` 108.460s; `adapters/process` y `app/delegate` en caché). Una corrida focalizada posterior al ajuste final también pasó para `adapters/process` (0.157s) y `app/delegate` (0.007s).
- `git diff --check`: pasó.
- Las pruebas de tabla cubren default 5, override de entorno, precedencia del flag explícito, `auto`, cero/negativo, entorno inválido, cola vacía, cola positiva, límite configurado y texto exacto del error normalizado.
- Límite: las issues #29–#31 siguen abiertas en GitHub. Este cambio no las cierra; la tabla A05 de concurrencia queda caracterizada en las pruebas de este trabajo, pero no se afirma que cubra las auditorías de #29 o `status --watch` de #30.

## 9. Decisiones y seguimiento
- La reserva de memoria `PANDORX_WORKER_MIN_FREE_MB` permanece en el worker: no participa en la resolución de concurrencia ni comparte su precedencia.
- Se conserva `WorkerConcurrencyCeiling` como acceso de compatibilidad para los consumidores de saturación; el cálculo de su valor predeterminado vive junto al resolver común.
- No se archiva todavía el PDD ni se cierran issues: falta revisión de la entrega y confirmar el estado de dependencias del backlog.
