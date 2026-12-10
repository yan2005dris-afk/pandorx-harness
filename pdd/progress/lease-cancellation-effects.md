# Plan: Cancelación por pérdida de lease y efectos externos

Status: progress

## 1. Descripción y alcance

Completar los criterios pendientes de #2 (propiedad del job) y #3 (heartbeat): comprobar que la pérdida de lease detiene la ejecución gestionada, evita escrituras obsoletas y deja recuperable el trabajo. Preservar los predicados SQL de propietario, generación, estado y vigencia ya integrados.

Evidencia previa: `executeJob` cancela un contexto ante un error de heartbeat; `cliexec.Run` usa `exec.CommandContext`. Las pruebas existentes comprueban el canal de error y fencing en SQLite, pero no prueban el proceso externo desde el worker. El checkpoint comprueba `context.Cause` antes de iniciarse y después utiliza `cleanupContext`, independiente de la cancelación: existe una ventana durante su ejecución. No se ha demostrado que los procesos descendientes terminen.

Límite del contrato: una comprobación previa de lease y un proceso cancelable no hacen atómicos SQLite y Git ni pueden deshacer una publicación remota ya aceptada. El plan no promete impedir todos los efectos del proveedor: deben documentarse las garantías, los riesgos residuales y la responsabilidad de cada proveedor. No crear una máquina de estados general, gestión integral de cancelación, reintentos ni un aislamiento de efectos externos universal (#7–#14).

Tamaño estimado: L (~500–800 líneas; sujeto a la auditoría).
Estrategia de entrega: Stacked PRs, cada uno ≤600 líneas contra su base inmediata; revisar el reparto tras las pruebas iniciales.

| PR | Base | Alcance verificable | Estimación |
|---|---|---|---|
| 1 | develop actualizado | Prueba de integración del worker con pérdida de lease, cancelación, persistencia y limpieza. | 200–350 líneas |
| 2 | PR 1 | Pruebas y, si proceden, controles de terminación de procesos y descendientes por plataforma. | 200–400 líneas |
| 3 | PR 2 | Checkpoint cancelable, comprobación de propiedad, prueba de carrera y documentación de límites. | 200–400 líneas |

Si la evidencia muestra que una corrección exige ampliar el alcance o que un PR no cumple el límite, presentar un plan revisado antes de implementar esa parte.

## 2. Dependencias previas

- PRs #19, #20, #16, #17 y #18 integrados; confirmar contenido real de `develop` y CI antes de comenzar.
- Issues #2 y #3 abiertos; respetar los contratos actuales de proveedores, CLI, worktrees y revisión humana.
- El checkout actual contiene cambios locales del hardening anterior y `AGENTS.md` sin seguimiento: preservarlos. Implementar en una rama y worktree aislados desde `develop` actualizado, sin alterar el checkout actual.
- Identificar todos los caminos de ejecución de proveedores y los sistemas soportados por CI antes de adoptar una solución de procesos. Unix y Windows requieren mecanismos diferentes; no asumir que un grupo de procesos funciona igual en ambos.

## 3. Specs numeradas

- **S1 — Worker y heartbeat:** con dos conexiones SQLite, un worker A en ejecución y B reclamando una generación nueva, demostrar que A recibe la causa, su proveedor retorna, no completa/falla/pausa el job de B y no emite un evento terminal atribuible a A. Cubrir también error de base, cancelación externa, éxito y agotamiento de reintentos transitorios. No producir efectos remotos reales.
- **S2 — Proceso:** un ejecutable falso lanza un hijo controlado y ambos anuncian readiness mediante IPC o archivos en `t.TempDir`. Tras cancelar, comprobar en un plazo acotado que padre e hijo no continúan; limpiar siempre el árbol. Verificar comportamiento específico de cada plataforma y las rutas comunes de proveedores. Implementar mecanismos específicos solo donde el soporte y las pruebas lo justifiquen.
- **S3 — Checkpoint:** comprobar lease inmediatamente antes del checkpoint gestionado por Pandorx y propagar un contexto cancelable durante Git. Probar cancelación antes y durante la operación con una barrera determinista; preservar o reportar cualquier cambio parcial sin sobrescribir el trabajo del nuevo propietario. No afirmar atomicidad entre Git y SQLite.
- **S4 — Auditoría de efectos:** enumerar operaciones administrativas, worktrees, checkpoints, eventos y efectos realizados por proveedores. Documentar cuáles comprueban propiedad o cancelación y cuáles no pueden quedar garantizados; conservar los datos y no limpiar el worktree de un propietario distinto. Distinguir solicitudes remotas ya aceptadas y procesos escapados del árbol gestionado.
- **S5 — Gates:** regresiones deterministas de S1–S4, `go test -race` en paquetes afectados, pruebas de concurrencia con SQLite independiente, builds de plataformas de CI y prueba de no regresión del flujo exitoso.

## 4. Contrato de entrada

- `executeJob`: contexto del worker, job reclamado con `JobID`, `WorkerID`, generación y lease vigente; proveedor controlado en pruebas.
- Fallos inyectables: lease expirado o reclamado por B; fallo SQLite no recuperable; contención transitoria; cancelación externa; barrera controlada de checkpoint.
- El ejecutor recibe el contexto de la delegación. El checkpoint recibe un contexto cancelable y una verificación de propiedad de lease; las operaciones de limpieza conservan su propio timeout, sin publicar cambios ni actuar sobre recursos del nuevo propietario.
- No cambiar flags CLI ni autorización de revisión; coordinar cambios de interfaz con todos sus adaptadores y mocks.

## 5. Contrato de salida

- Tras perder el lease, la ejecución anterior retorna con la causa identificable y no cambia el estado ni el resultado del job reclamado por B; no emite resultado terminal propio.
- Los procesos locales gestionados terminan dentro del plazo definido por plataforma; el alcance de descendientes que se pueda garantizar queda probado y documentado. Si no se puede garantizar una plataforma, reportar la limitación en vez de fingir éxito.
- Ningún checkpoint nuevo gestionado se inicia después de observar pérdida de propiedad. Si la pérdida ocurre durante Git, se cancela lo posible y se informa y conserva cualquier estado parcial. Ningún chequeo previo garantiza que un efecto externo no ocurra después por una carrera.
- La limpieza no elimina el worktree ni resultados de otro propietario; los artefactos parciales se conservan o reportan según la política existente.
- Las pruebas no usan credenciales ni llaman a proveedores externos. Cerrar #2/#3 solo tras evaluar todos sus criterios y la evidencia; no cerrarlos automáticamente.

## 6. Seguridad y resiliencia

Usar solo bases SQLite y repositorios Git creados en `t.TempDir`; ejecutables falsos locales con proceso hijo controlado. Las pruebas tienen plazos explícitos y cleanup incluso al fallar. No enviar señales por nombre ni a grupos de procesos ajenos; identificar exactamente los procesos creados por cada prueba. No usar datos ni worktrees reales.

`exec.CommandContext` garantiza señalización al proceso directamente gestionado, no demuestra la terminación de descendientes. Revisar carreras de salida, bloqueo de pipes, señales y procesos que se desacoplan; evitar afirmar soporte universal. Verificar que los procesos realmente terminan antes de liberar recursos. Los efectos remotos aceptados no son reversibles mediante fencing local; documentar esta limitación. No se propone migración SQLite ni cambios destructivos de esquema.

## 7. Archivos afectados

- `cmd/pandorx/worker_cmd.go` y pruebas de heartbeat/worker: propagación de causa, checkpoint y escenarios integrados.
- `internal/orchestration/adapters/providers/cliexec/`: proceso cancelable, pruebas y archivos específicos de plataforma si la evidencia exige cambios.
- `internal/orchestration/app/run_flow/worktree.go` y sus pruebas: checkpoint, cleanup y preservación.
- `internal/project/app/delegate_jobs/` y `internal/project/adapters/sqlite/`: únicamente si hace falta un puerto de comprobación de lease y sus pruebas de concurrencia.
- Adaptadores de proveedor, mocks y documentación solo donde la auditoría detecte contratos afectados. No tocar `docs/tesis/**`.

## 8. Evidencia

Plataforma: Linux, Go local, sin ejecución de CI ni artefactos enlazables. Los comandos se ejecutaron desde la raíz del worktree.

- **PR1-C1 — S1; requerido: sí; estado: failed.** Exit 1: el build informó tres asignaciones con seis variables frente a cinco valores del fixture; no se ejecutaron tests. Corregido antes de C2. Enlace: no disponible (salida local).

  Comando:
  ```sh
  gofmt -w cmd/pandorx/worker_lease_integration_test.go && go test ./cmd/pandorx -run 'TestExecuteJob(LeaseLossCancelsProviderAndPreservesNewOwner|HeartbeatFailureCancelsProvider|SuccessfulFlowPublishesCompletion)$' -count=10 -v
  ```

- **PR1-C2 — S1; requerido: sí; estado: passed.** Exit 0: los tres casos pasaron 10 veces; `ok .../cmd/pandorx 2.617s`. Enlace: no disponible (salida local).

  Comando:
  ```sh
  gofmt -w cmd/pandorx/worker_lease_integration_test.go && go test ./cmd/pandorx -run 'TestExecuteJob(LeaseLossCancelsProviderAndPreservesNewOwner|HeartbeatFailureCancelsProvider|SuccessfulFlowPublishesCompletion)$' -count=10 -v
  ```

- **PR1-C3 — S1, S5; requerido: sí; estado: failed.** Exit 1: los tests de comandos `delegate`/`job children` fueron rechazados por la guardia de rol con `PANDORX_DELEGATED_ROLE=implementer`. Enlace: no disponible (salida local).

  Comando:
  ```sh
  go test ./cmd/pandorx -count=1
  ```

- **PR1-C4 — S1, S5; requerido: no; estado: passed.** Exit 0: el test que fallaba por la guardia pasó (`0.083s`), confirmando el efecto del entorno heredado. Enlace: no disponible (salida local).

  Comando:
  ```sh
  env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx -run '^TestDelegateCommandRunsTheDelegationAndSealsTheStep$' -count=1 -v
  ```

- **PR1-C5 — S1, S5; requerido: sí; estado: failed.** Exit 1: cinco casos pasaron, pero el caso de heartbeat quedó `running` en vez de `failed`; el TTL de 150 ms expiró bajo `-race` antes de persistir. Corregido aumentando ese TTL a 3 s antes de C6. Enlace: no disponible (salida local).

  Comando:
  ```sh
  env -u PANDORX_DELEGATED_ROLE go test -race ./cmd/pandorx -run '^(TestExecuteJob(LeaseLossCancelsProviderAndPreservesNewOwner|HeartbeatFailureCancelsProvider|SuccessfulFlowPublishesCompletion)|TestHeartbeatReportsLostLease|TestHeartbeatReportsDatabaseFailure|TestWorkerExecuteJobUnauthorizedFails)$' -count=1 -v
  ```

- **PR1-C6 — S1, S5; requerido: sí; estado: passed.** Exit 0: los seis casos pasaron en las tres repeticiones; `ok .../cmd/pandorx 11.417s`. Enlace: no disponible (salida local).

  Comando:
  ```sh
  env -u PANDORX_DELEGATED_ROLE go test -race ./cmd/pandorx -run '^(TestExecuteJob(LeaseLossCancelsProviderAndPreservesNewOwner|HeartbeatFailureCancelsProvider|SuccessfulFlowPublishesCompletion)|TestHeartbeatReportsLostLease|TestHeartbeatReportsDatabaseFailure|TestWorkerExecuteJobUnauthorizedFails)$' -count=3 -v
  ```

- **PR1-C7 — S1, S5; requerido: sí; estado: passed.** Exit 0: paquete completo `ok .../cmd/pandorx 454.224s`. Enlace: no disponible (salida local).

  Comando:
  ```sh
  env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx -count=1
  ```

- **PR1-C8 — S1; requerido: sí; estado: not_run.** No se ejecutaron cancelación externa ni agotamiento de reintentos transitorios; se omitieron explícitamente porque no forman parte de los escenarios asignados a esta unidad PR1. Evidencia pendiente para completar S1 global. Comando/CI: ninguno ejecutado. Enlace: no aplica.
- **PR1-C9 — S2, S3; requerido: no para PR1; estado: not_run.** Se excluyeron explícitamente de esta unidad; no hay evidencia de procesos descendientes o checkpoint. Comando/CI: ninguno ejecutado. Enlace: no aplica.
- **PR1-C10 — S1, S5; requerido: sí; estado: passed.** Exit 0; `gofmt -d` y `git diff --check` no emitieron errores; quedaron únicamente el test nuevo y este plan. El test ocupa 300 líneas y el PDD 61 adiciones/1 eliminación (362 líneas en total). Enlace: no disponible (salida local).

  Comando:
  ```sh
  gofmt -d cmd/pandorx/worker_lease_integration_test.go && git diff --check && git status --short && git diff --numstat -- pdd/progress/lease-cancellation-effects.md && wc -l cmd/pandorx/worker_lease_integration_test.go
  ```

En PR1, la integración demuestra que A recibe `ErrLeaseLost`, el proveedor retorna, B conserva estado/propietario/generación/resultado y A no emite evento terminal de job; también demuestra cancelación por error de heartbeat y finalización exitosa. No se cubren aquí procesos descendientes ni checkpoints, y la evidencia restante de S1 está identificada en C8.

## 9. Revisión y memoria

Pendiente de revisión. Contrastar cada criterio pendiente de #2 y #3 con pruebas concretas. Si se toma una decisión duradera, registrarla en memoria con referencia verificable y anotar aquí su ID y estado; no cerrar un issue solo por haber completado el plan.
