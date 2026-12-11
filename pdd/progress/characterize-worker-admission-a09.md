# Plan: [A09] Caracterizar admisión y reserva antes del claim

Status: progress

## 1. Descripción y alcance
[A09] Caracterizar admisión y reserva antes del claim

Tamaño estimado: S (~10-50 líneas).
Estrategia de entrega: Single Pull Request a `develop`.

## 2. Dependencias previas
- A01 #27 merged: worker runtime characterization
- A05 #31 merged: worker configuration inventory
- A08 #34 completed: administrative transition CAS

## 3. Specs numeradas
- **S1**: S1: Límite efectivo de concurrencia — Añadir pruebas deterministas del worker que demuestren capacidad 1 y N bajo saturación, verificando que la ejecución concurrente nunca supera el límite configurado.
- **S2**: S2: Admisión antes de claim y orden observable — Caracterizar que la reserva de capacidad/memoria ocurre antes del claim y documentar exactamente las garantías de orden que ofrece el store actual, sin asumir FIFO si no está garantizado.
- **S3**: S3: Alcance y límites operativos — Registrar evidencia y limitaciones: límites de slots y gate son por proceso; describir interacción con native overflow sin duplicar sus pruebas existentes; excluir coordinación global multiproceso (A11 #37).

## 4. Contrato de entrada
Worker CLI existente, job service SQLite temporal, proveedor de prueba bloqueable, concurrency fija y admission gate controlado.

## 5. Contrato de salida
Pruebas de caracterización deterministas y evidencia/documentación PDD que establecen capacidad 1/N, comportamiento al saturarse, claim/admisión y alcance por proceso.

## 6. Seguridad y resiliencia
Pruebas aisladas sin proveedores reales ni modificación de datos de usuario; no cambiar contratos, esquema ni política de ejecución.
- Destructive Testing Plan:
  Usar SQLite y workspace efímeros bajo t.TempDir(); controlar proveedor y memoria mediante fakes; cancelar contextos y liberar goroutines en cleanup.

## 7. Archivos afectados
- `cmd/pandorx/worker_cmd_test.go`
- `pdd/progress/characterize-worker-admission-a09.md`

## 8. Evidencia y garantías observadas

### S1: capacidad y saturación
- `TestWorkerRunOnceAdmissionConcurrency` usa SQLite y workspace temporales, un proveedor bloqueable y jobs con `RequireReviewApproval` explícitamente falso. Con capacidades 1 y 3 mantiene respectivamente 1 y 3 llamadas activas mientras quedan jobs queued; después libera el fake y comprueba que todos terminan `done` y que el máximo no supera la capacidad.
- Con memoria fake bajo la reserva, la primera ejecución se admite cuando no hay slots en uso; workers adicionales esperan antes de claim y la cola conserva sus jobs. Al elevar memoria, la ejecución llega al límite configurado.

### S2: reserva antes del claim y orden
- `TestWorkerAdmissionReservationPrecedesClaim` pausa el segundo `Claim` en un wrapper del repositorio, antes de delegar al SQLite real. En ese punto el gate ya muestra dos reservas y todavía hay un job queued; al reanudar, arranca la segunda llamada del proveedor.
- `DelegateJobRepositorySQLite.claimOnce` selecciona en cada intento el candidato claimable con `ORDER BY seq ASC`; el `UPDATE` condicional CAS verifica estado y generación de lease. La garantía observable aquí es el orden de selección del candidato por `seq`; no se infiere orden FIFO de inicio o finalización entre workers concurrentes, y las pruebas no asertan ese orden.
- El gate permite un job cuando `running == 0`, incluso si la memoria disponible está bajo la reserva; con slots ocupados, la admisión espera el umbral. Esta condición explica el primer inicio en las pruebas con memoria fake en cero.

### S3: alcance operativo
- `admissionGate.running` es estado en memoria del proceso; `runOnce` crea la cantidad indicada de goroutines de ejecución. Las pruebas caracterizan esta instancia, no un límite agregado entre procesos. La exclusión mutua de claims de SQLite no constituye coordinación global de memoria/capacidad; multiproceso queda para A11 #37.
- Native overflow es una ruta de delegación distinta: ante capacidad externa saturada, la capa de delegate puede devolver `capacity_saturated` para que el host ejecute su subagente nativo. No comparte ni modifica el admission gate del worker; se conserva su cobertura existente, sin duplicarla en estos tests.
- Cambios limitados a `cmd/pandorx/worker_cmd_test.go` y esta evidencia; sin cambios de producción, esquema, contratos ni coordinación multiproceso. La tarea permanece en `progress` y los issues no se cierran.

### Registro de verificación
- **C1 — S1/S2/S3; required: yes; state: passed.** Comando: `go test ./cmd/pandorx -run 'TestWorkerRunOnceContinuousDrain|TestAdmissionGate|TestNativeOverflowCommand' -count=1 -v`. Exit code: `0`. Salida observada: `TestAdmissionGate`, `TestWorkerRunOnceContinuousDrain` y `TestNativeOverflowCommand` pasan (`ok .../cmd/pandorx 0.295s`). Enlace de salida: no disponible (salida local).
- **C2 — S1/S2; required: no; state: failed.** Comando: `gofmt -w cmd/pandorx/worker_cmd_test.go && go test ./cmd/pandorx -run 'TestWorkerRunOnceAdmissionConcurrency|TestWorkerAdmissionReservationPrecedesClaim' -count=1 -v`. Exit code: `1`. Salida observada: los tests focalizados no drenaron la cola (`runOnce did not drain the queue` / `runOnce did not finish`); la señal de inicio del fake podía bloquearse durante llamadas posteriores del proveedor. Enlace de salida: no disponible (salida local).
- **C3 — S1/S2; required: no; state: failed.** Comando: `go test ./cmd/pandorx -run 'TestWorkerRunOnceAdmissionConcurrency/capacity_1$' -count=1 -timeout=4s -v`. Exit code: `1`. Salida observada: timeout diagnóstico; la traza situó el bloqueo en `blockingProvider.Complete` al enviar a `started`. Se cambió esa señal por envío no bloqueante; el test final conserva buffer para observar la concurrencia inicial. Enlace de salida: no disponible (salida local).
- **C4 — S1/S2; required: yes; state: passed.** Comando: `gofmt -w cmd/pandorx/worker_cmd_test.go && go test ./cmd/pandorx -run 'TestWorkerRunOnceAdmissionConcurrency|TestWorkerAdmissionReservationPrecedesClaim' -count=1 -v`. Exit code: `0`. Salida observada: capacidades 1 y 3 y `TestWorkerAdmissionReservationPrecedesClaim` pasan (`ok .../cmd/pandorx 0.817s`). Enlace de salida: no disponible (salida local).
- **C5 — S1/S2; required: no; state: passed.** Comando: `go test -race ./cmd/pandorx -run 'TestWorkerRunOnceAdmissionConcurrency|TestWorkerAdmissionReservationPrecedesClaim' -count=1`. Exit code: `0`. Salida observada: `ok .../cmd/pandorx 5.527s`; sin reporte del race detector. Enlace de salida: no disponible (salida local).
- **C6 — S1/S2; required: yes; state: passed.** Comando: `go test ./cmd/pandorx -run 'TestWorkerRunOnceAdmissionConcurrency|TestWorkerAdmissionReservationPrecedesClaim' -count=10`. Exit code: `0`. Salida observada: `ok .../cmd/pandorx 8.159s`. Enlace de salida: no disponible (salida local).
- **C7 — S1/S2/S3; required: no; state: failed.** Comando: `go test ./cmd/pandorx -count=1`. Exit code: `1` (suite terminó en `121.867s`). Salida observada: varios tests de delegate y job-children fallaron porque la guarda del entorno del rol `implementer` rechaza invocar esos comandos (“send any request for additional work to the parent orchestrator”); las pruebas focalizadas sí se ejecutaron por separado. Enlace de salida: no disponible (salida local).
- **C8 — S3; required: no; state: not_run.** Comando intentado: `go test ./internal/orchestration/app/delegate -run 'TestNativeOverflow' -count=1 -v`. Resultado: exit code `0`, pero Go informó `[no tests to run]`; el filtro no coincidió con el nombre existente. No se cuenta como verificación ejecutada. Enlace de salida: no disponible (salida local).
- **C9 — S3; required: yes; state: passed.** Comando: `go test ./internal/orchestration/app/delegate -run 'TestBackgroundDelegationOverflowsToNativeWhenSaturated|TestOverflowNeedsTheHost' -count=1 -v`. Exit code: `0`. Salida observada: ambos tests pasan, incluidos los casos de saturación, cola que llena el slot, política denegada y falta de puerto de overflow (`ok .../delegate 0.004s`). Enlace de salida: no disponible (salida local).
- **C10 — S3; required: no; state: passed.** Comando: `go test ./cmd/pandorx -run 'TestNativeOverflowCommand' -count=1 -v`. Exit code: `0`. Salida observada: `TestNativeOverflowCommand` pasa (`ok .../cmd/pandorx 0.007s`). Enlace de salida: no disponible (salida local).
- **C11 — S1/S2; required: yes; state: passed.** Comando: `git status --short && git diff --check && git diff --stat`. Exit code: `0`. Salida observada: `git diff --check` no reportó errores; antes de esta actualización PDD, el diff contenía `cmd/pandorx/worker_cmd_test.go` (287 inserciones, 1 eliminación). Enlace de salida: no disponible (salida local).
- **C12 — S1/S2/S3; required: no; state: not_run.** Job CI: no se inició un job CI en esta ejecución local; no hay resultado ni enlace de CI. La suite y comprobaciones locales arriba son la evidencia disponible.
- **C13 — S1/S2/S3; required: yes; state: passed.** Comando: `git diff --check && git status --short`. Exit code: `0`. Salida observada: `git diff --check` sin errores y únicamente `cmd/pandorx/worker_cmd_test.go` y `pdd/progress/characterize-worker-admission-a09.md` modificados. Enlace de salida: no disponible (salida local).
