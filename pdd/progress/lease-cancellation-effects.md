# Plan: Cancelación por pérdida de lease y efectos externos

Status: progress

## 1. Descripción y alcance

Completar los criterios pendientes de #2 (propiedad del job) y #3 (heartbeat): comprobar que la pérdida de lease detiene la ejecución gestionada, evita escrituras obsoletas y deja recuperable el trabajo. Preservar los predicados SQL de propietario, generación, estado y vigencia ya integrados.

Evidencia previa a PR2: `executeJob` cancela un contexto ante un error de heartbeat; `cliexec.Run` usaba `exec.CommandContext`. Las pruebas de PR1 cubren el canal de error y fencing en SQLite, pero no prueban el proceso externo desde el worker. El checkpoint comprueba `context.Cause` antes de iniciarse y después utiliza `cleanupContext`, independiente de la cancelación: existe una ventana durante su ejecución. La prueba de proceso de PR2 confirmó que el hijo seguía vivo y retenía pipes tras matar solo al padre; el checkpoint permanece fuera de alcance.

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

`exec.CommandContext` por sí solo solo señaliza al proceso directo. PR2 crea un grupo privado por comando en Unix y, al cancelar, envía SIGKILL únicamente a ese grupo; descendientes que permanezcan en él terminan junto al padre. Un descendiente que se desacopla creando otro grupo/sesión queda fuera de esa garantía: `WaitDelay` limita a un segundo la espera por pipes, pero no lo mata. En Windows se cancela solo el proceso directo; `WaitDelay` limita el bloqueo por pipes, no garantiza terminar descendientes. No se envían señales por nombre ni a grupos ajenos. Los efectos remotos aceptados no son reversibles mediante fencing local; no se propone migración SQLite ni cambios destructivos de esquema.

## 7. Archivos afectados

- `cmd/pandorx/worker_cmd.go` y pruebas de heartbeat/worker: propagación de causa, checkpoint y escenarios integrados.
- `internal/orchestration/adapters/providers/cliexec/`: proceso cancelable, pruebas y archivos específicos de plataforma si la evidencia exige cambios.
- `internal/orchestration/app/run_flow/worktree.go` y sus pruebas: checkpoint, cleanup y preservación.
- `internal/project/app/delegate_jobs/` y `internal/project/adapters/sqlite/`: únicamente si hace falta un puerto de comprobación de lease y sus pruebas de concurrencia.
- Adaptadores de proveedor, mocks y documentación solo donde la auditoría detecte contratos afectados. No tocar `docs/tesis/**`.

## 8. Evidencia

Plataforma: Linux/amd64, Go 1.27.4 local; sin ejecución de CI ni artefactos enlazables. Los builds cruzados de macOS/arm64 y Windows/amd64 se ejecutaron desde la raíz del worktree; no hubo runners nativos de esos sistemas.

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

- **PR2-C0 — S2; requerido: sí; estado: failed.** Reproducción pre-fix intencional; exit 1: el proceso hijo retuvo los pipes y `cliexec.Run` no retornó dentro de 3 s (`cliexec.Run remained blocked after cancellation while a descendant held its pipes`). El cleanup controlado finalizó el hijo. Evidencia local, sin enlace.

  Comando:
  ```sh
  go test ./internal/orchestration/adapters/providers/cliexec -run '^TestRunCancellationStopsManagedProcessTree$' -count=1 -v
  ```

- **PR2-C1 — S2, S5; requerido: sí; estado: passed.** Exit 0: padre e hijo gestionados dejaron de actualizar heartbeats; el descendiente desacoplado siguió activo según el límite documentado, `Run` retornó en 1,20 s y el cleanup cooperativo lo detuvo. `ok .../cliexec 1.507s`. Sin enlace (salida local).

  Comando:
  ```sh
  go test ./internal/orchestration/adapters/providers/cliexec -run '^TestRun(CancellationStopsManagedProcessTree|BoundsWaitForDetachedDescendant)$' -count=1 -v
  ```

- **PR2-C2 — S2, S5; requerido: sí; estado: passed.** Exit 0: todos los tests del paquete cliexec pasaron con detector de carreras; `ok .../cliexec 11.253s`. Sin enlace (salida local).

  Comando:
  ```sh
  go test -race ./internal/orchestration/adapters/providers/cliexec -count=1
  ```

- **PR2-C3 — S2, S5; requerido: sí; estado: passed.** Exit 0: todos los paquetes de providers pasaron (`antigravity`, `claude`, `cliexec`, `codex`, `demuxer`, `gemini`, `junie`, `mcode`, `minimax`, `mock`, `ollama`, `opencode`, `textutil`). Sin enlace (salida local).

  Comando:
  ```sh
  go test ./internal/orchestration/adapters/providers/... -count=1
  ```

- **PR2-C4 — S2, S5; requerido: sí; estado: passed.** Exit 0; build Linux/amd64 de `cmd/pandorx`, sin salida de error. Binario temporal en scratch; sin enlace.

  Comando:
  ```sh
  GOOS=linux GOARCH=amd64 go build -o "$JUNIE_TMPDIR/pandorx-linux" ./cmd/pandorx
  ```

- **PR2-C5 — S2, S5; requerido: sí; estado: passed.** Exit 0; build cruzado macOS/arm64 de `cmd/pandorx`, sin salida de error. Binario temporal en scratch; sin enlace.

  Comando:
  ```sh
  GOOS=darwin GOARCH=arm64 go build -o "$JUNIE_TMPDIR/pandorx-darwin" ./cmd/pandorx
  ```

- **PR2-C6 — S2, S5; requerido: sí; estado: passed.** Exit 0; build cruzado Windows/amd64 de `cmd/pandorx`, sin salida de error. Binario temporal en scratch; sin enlace.

  Comando:
  ```sh
  GOOS=windows GOARCH=amd64 go build -o "$JUNIE_TMPDIR/pandorx-windows.exe" ./cmd/pandorx
  ```

- **PR2-C7 — S2, S5; requerido: sí; estado: passed.** Exit 0; los tests del paquete cliexec compilaron para Darwin/arm64. No se ejecutaron en macOS nativo; binario temporal en scratch, sin enlace.

  Comando:
  ```sh
  GOOS=darwin GOARCH=arm64 go test -c -o "$JUNIE_TMPDIR/cliexec-darwin.test" ./internal/orchestration/adapters/providers/cliexec
  ```

- **PR2-C8 — S2, S5; requerido: sí; estado: passed.** Exit 0; los tests del paquete cliexec compilaron para Windows/amd64. No se ejecutaron en Windows nativo; binario temporal en scratch, sin enlace.

  Comando:
  ```sh
  GOOS=windows GOARCH=amd64 go test -c -o "$JUNIE_TMPDIR/cliexec-windows.test.exe" ./internal/orchestration/adapters/providers/cliexec
  ```

- **PR2-C9 — S2; requerido: sí; estado: not_run.** No se ejecutó la prueba de proceso en macOS nativo; el entorno disponible es Linux y no hay runner local macOS. El test sí compiló para Darwin/arm64 en C7. Comando/CI: ninguno. Sin enlace.
- **PR2-C10 — S2; requerido: sí; estado: not_run.** No se ejecutó la prueba de proceso en Windows nativo; el entorno disponible es Linux y el workflow CI solo corre tests en Ubuntu. Los tests compilaron para Windows/amd64 en C8. La implementación documenta que solo cancela el proceso directo y no garantiza terminar al descendiente. Comando/CI: ninguno. Sin enlace.
- **PR2-C11 — S1, S3, S4, S5; requerido: no para PR2; estado: not_run.** No se ejecutó la suite completa de `cmd/pandorx`, ni se implementaron las pruebas de checkpoint/auditoría fuera de S2, conforme al alcance exclusivo PR2/S2. Comando/CI: ninguno. Sin enlace.
- **PR2-C12 — S2, S5; requerido: sí; estado: passed.** Exit 0: `gofmt -d` y `git diff --check` no emitieron errores; el diff suma 374 líneas contando 94 rastreadas (88 adiciones, 6 eliminaciones) y 280 de cuatro archivos nuevos (<600). Sin enlace (salida local).

  Comandos:
  ```sh
  gofmt -d internal/orchestration/adapters/providers/cliexec/cliexec.go internal/orchestration/adapters/providers/cliexec/command_unix.go internal/orchestration/adapters/providers/cliexec/command_windows.go internal/orchestration/adapters/providers/cliexec/command_other.go internal/orchestration/adapters/providers/cliexec/process_tree_unix_test.go && git diff --check && git diff --stat && git diff --numstat && git status --short
  wc -l internal/orchestration/adapters/providers/cliexec/command_other.go internal/orchestration/adapters/providers/cliexec/command_unix.go internal/orchestration/adapters/providers/cliexec/command_windows.go internal/orchestration/adapters/providers/cliexec/process_tree_unix_test.go && git diff --numstat
  ```

En PR1, la integración demuestra que A recibe `ErrLeaseLost`, el proveedor retorna, B conserva estado/propietario/generación/resultado y A no emite evento terminal de job; también demuestra cancelación por error de heartbeat y finalización exitosa. PR2 confirma terminación del padre e hijo en el grupo gestionado Unix y retorno acotado ante un descendiente desacoplado. S3 y la evidencia restante de S1 siguen pendientes.

## 9. Revisión y memoria

Pendiente de revisión. Contrastar cada criterio pendiente de #2 y #3 con pruebas concretas. La búsqueda de memoria del proyecto no estuvo disponible en este worktree (`pandorx memory search`: database not found); no se registró memoria. Si se toma una decisión duradera, registrarla con referencia verificable y anotar aquí su ID y estado; no cerrar un issue solo por haber completado el plan.
