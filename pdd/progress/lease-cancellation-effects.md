# Plan: Cancelación por pérdida de lease y efectos externos

Status: progress

## 1. Descripción y alcance

Completar los criterios pendientes de #2 (propiedad del job) y #3 (heartbeat): comprobar que la pérdida de lease detiene la ejecución gestionada, evita escrituras obsoletas y deja recuperable el trabajo. Preservar los predicados SQL de propietario, generación, estado y vigencia ya integrados.

Evidencia previa a PR3: PR1 demostró cancelación por pérdida de lease/heartbeat y fencing SQLite; PR2 probó terminación del proceso gestionado en Unix y el límite de descendientes desacoplados. Antes de PR3, el checkpoint solo comprobaba `context.Cause` antes de iniciarse y luego usaba `cleanupContext`, independiente de la cancelación; C0 reproduce esa ventana. PR3 la cierra con lectura de ownership sin renovar, contexto del worker para Git y preservación de cambios parciales (C1–C4), sin prometer atomicidad entre SQLite y Git.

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

- **PR3-C0 — S3; requerido: sí; estado: failed.** Reproducción pre-fix, exit 1: tras transferir el lease a B, el worktree parcial desaparecía; la prueba con Git bloqueado no terminaba porque el checkpoint usaba contexto independiente. Corregido y repetido en C2; sin enlace (salida local).

  Comando:
  ```sh
  env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx -run '^TestExecuteJob(DoesNotCheckpointAfterLeaseIsReclaimed|CancelsGitCheckpointWhenLeaseIsLost)$' -count=1 -v
  ```

- **PR3-C1 — S3, S5; requerido: sí; estado: passed.** Exit 0: SQLite verificó lease válida sin modificar expiry/heartbeat, y rechazó worker/generación incorrectos, expiración y generación reclamada; los tests de dos conexiones y fencing también pasaron. `ok .../internal/project/adapters/sqlite 0.064s`. Sin enlace (salida local).

  Comando:
  ```sh
  go test ./internal/project/adapters/sqlite -run '^(TestVerifyLeaseChecksOwnershipWithoutRenewing|TestLostLeaseCannotWrite|TestTwoWorkersClaimTheSameJobOnce)$' -count=1 -v
  ```

- **PR3-C2 — S1, S3, S5; requerido: sí; estado: passed.** Exit 0: cinco casos pasaron, incluidos cambio de owner antes del checkpoint, cancelación durante `git commit` con estado parcial staged preservado, pérdida de lease/heartbeat, no emisión terminal obsoleta y flujo exitoso. `ok .../cmd/pandorx 1.641s`. Sin enlace (salida local).

  Comando:
  ```sh
  env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx -run '^(TestExecuteJob(DoesNotCheckpointAfterLeaseIsReclaimed|CancelsGitCheckpointWhenLeaseIsLost|LeaseLossCancelsProviderAndPreservesNewOwner|HeartbeatFailureCancelsProvider|SuccessfulFlowPublishesCompletion))$' -count=1 -v
  ```

- **PR3-C3 — S3, S5; requerido: sí; estado: passed.** Exit 0; los tres tests SQLite de ownership y concurrencia pasaron con detector de carreras; `ok .../internal/project/adapters/sqlite 1.849s`. Sin enlace.

  Comando:
  ```sh
  go test -race ./internal/project/adapters/sqlite -run '^(TestVerifyLeaseChecksOwnershipWithoutRenewing|TestLostLeaseCannotWrite|TestTwoWorkersClaimTheSameJobOnce)$' -count=1 -v
  ```

- **PR3-C4 — S1, S3, S5; requerido: sí; estado: passed.** Exit 0; los cinco escenarios worker pasaron con `-race`; repetición final tras robustecer el fixture: `ok .../cmd/pandorx 5.699s`. Sin enlace.

  Comando:
  ```sh
  env -u PANDORX_DELEGATED_ROLE go test -race ./cmd/pandorx -run '^(TestExecuteJob(DoesNotCheckpointAfterLeaseIsReclaimed|CancelsGitCheckpointWhenLeaseIsLost|LeaseLossCancelsProviderAndPreservesNewOwner|HeartbeatFailureCancelsProvider|SuccessfulFlowPublishesCompletion))$' -count=1 -v
  ```

- **PR3-C5 — S3, S5; requerido: sí; estado: passed.** Exit 0; build Linux/amd64 de `cmd/pandorx`, sin salida de error; binario temporal en scratch.

  Comando:
  ```sh
  GOOS=linux GOARCH=amd64 go build -o "$JUNIE_TMPDIR/pandorx-pr3-linux" ./cmd/pandorx
  ```

- **PR3-C6 — S3, S5; requerido: sí; estado: passed.** Exit 0; build cruzado macOS/arm64 de `cmd/pandorx`, sin salida de error; no equivale a test nativo.

  Comando:
  ```sh
  GOOS=darwin GOARCH=arm64 go build -o "$JUNIE_TMPDIR/pandorx-pr3-darwin" ./cmd/pandorx
  ```

- **PR3-C7 — S3, S5; requerido: sí; estado: passed.** Exit 0; build cruzado Windows/amd64 de `cmd/pandorx`, sin salida de error; no equivale a test nativo.

  Comando:
  ```sh
  GOOS=windows GOARCH=amd64 go build -o "$JUNIE_TMPDIR/pandorx-pr3-windows.exe" ./cmd/pandorx
  ```

- **PR3-C8 — S3, S5; requerido: no; estado: not_run.** No se ejecutó el test de proceso/checkpoint en Windows nativo; el entorno es Linux y el test con barrera usa wrapper POSIX (se omite explícitamente en Windows). El build cruzado de C7 solo verifica compilación. No hay CI/artifact disponible para esta ejecución; enlace: no aplica.
- **PR3-C9 — S5; requerido: no; estado: not_run.** No se ejecutó la suite completa `cmd/pandorx`, conforme a la instrucción explícita de esta tarea; el flujo exitoso y escenarios pertinentes se cubren en C2/C4/C16. Comando omitido: `env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx -count=1`. No hay exit code, salida ni CI/log por tratarse de una omisión solicitada; enlace: no aplica.
- **PR3-C10 — S4; requerido: sí; estado: passed.** Auditoría estática mediante `grep_search` en `internal/project/adapters/sqlite` (`SET state =|UPDATE delegation_jobs|INSERT INTO delegation_jobs`, 19 resultados), `cmd/pandorx/worker_cmd.go` (efectos worker, 12 resultados), `internal/orchestration/adapters/delegation` (resumen de transiciones, 7 resultados) y `internal/orchestration/adapters/providers` (contextos de proceso/HTTP, 11 resultados). Se contrastaron los predicados en SQLite y los emisores en el worker; hallazgo no cubierto: `Expire` no usa lease, su SQL permite cualquier estado no terminal aunque el comentario diga “stale queued”, y no se encontraron callsites en `cmd` ni `internal`. Se documenta para revisión futura, sin alterar el alcance. Resultado observado: coincidencias completas en cada búsqueda; no aplica exit code de shell ni enlace.
- **PR3-C11 — S3, S5; requerido: sí; estado: passed.** Exit 0; repetición final de las suites completas de `delegate_jobs` y SQLite: `delegate_jobs 0.151s`, `sqlite 2.867s`. Sin enlace.

  Comando:
  ```sh
  go test ./internal/project/app/delegate_jobs ./internal/project/adapters/sqlite -count=1
  ```
- **PR3-C12 — S3, S4, S5; requerido: sí; estado: passed.** Exit 0; `gofmt -l` no reportó archivos, `git diff --check` no emitió errores y el diff final es de 413 líneas: 6 archivos, 407 inserciones y 6 eliminaciones (<600). `git status --short` mostró únicamente los cinco archivos de implementación/pruebas y este PDD; sin enlace.

  Comando:
  ```sh
  test -z "$(gofmt -l cmd/pandorx/worker_cmd.go cmd/pandorx/worker_lease_integration_test.go internal/project/adapters/sqlite/delegate_job_lease_test.go internal/project/adapters/sqlite/delegate_job_repository_sqlite.go internal/project/app/delegate_jobs/service.go)" && git diff --check && git diff --stat && git diff --numstat && git status --short
  ```

- **PR3-C13 — S3, S5; requerido: sí; estado: failed.** Reproducción pre-fix, exit 1 tras 39,22 s: Git bloqueado no se canceló por timeout; al liberarlo, `executeJob` devolvió nil en vez de falla (`executeJob did not bound the blocked Git checkpoint; returned <nil>`), reproduciendo el riesgo de éxito con checkpoint incompleto. Corregido antes de C15. Sin enlace (salida local).

  Comando:
  ```sh
  gofmt -w cmd/pandorx/worker_lease_integration_test.go && env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx -run '^TestExecuteJobFailsWhenGitCheckpointTimesOut$' -count=1 -v
  ```

- **PR3-C14 — S3, S5; requerido: sí; estado: failed.** Primera prueba posterior al fix, exit 1 tras 30,23 s. Las aserciones del timeout, estado fallido y patch parcial pasaron, pero el test supuso `worktree/<jobID>` y Git reportó `fatal: invalid object name 'worktree/job-checkpoint-timeout'`; se corrigió para leer el ref del archivo `.branch`. Sin enlace (salida local).

  Comando:
  ```sh
  gofmt -w cmd/pandorx/worker_cmd.go cmd/pandorx/worker_lease_integration_test.go && env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx -run '^TestExecuteJobFailsWhenGitCheckpointTimesOut$' -count=1 -v
  ```

- **PR3-C15 — S3, S5; requerido: sí; estado: passed.** Exit 0; test determinista de Git bloqueado completado en 30,20 s. Confirmó lease vigente durante la espera, error `DeadlineExceeded`, estado/evento `failed` y persistencia de los cambios parciales en branch y patch. `ok .../cmd/pandorx 30.206s`. Sin enlace (salida local).

  Comando:
  ```sh
  gofmt -w cmd/pandorx/worker_cmd.go cmd/pandorx/worker_lease_integration_test.go && env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx -run '^TestExecuteJobFailsWhenGitCheckpointTimesOut$' -count=1 -v
  ```

- **PR3-C16 — S1, S3, S5; requerido: sí; estado: passed.** Exit 0; los seis escenarios dirigidos de pérdida de lease, heartbeat, éxito, checkpoint antes/después de pérdida y timeout pasaron con `-race`; `ok .../cmd/pandorx 36.918s`. Sin enlace (salida local).

  Comando:
  ```sh
  env -u PANDORX_DELEGATED_ROLE go test -race ./cmd/pandorx -run '^(TestExecuteJob(DoesNotCheckpointAfterLeaseIsReclaimed|CancelsGitCheckpointWhenLeaseIsLost|LeaseLossCancelsProviderAndPreservesNewOwner|HeartbeatFailureCancelsProvider|SuccessfulFlowPublishesCompletion|FailsWhenGitCheckpointTimesOut))$' -count=1 -v
  ```

- **PR3-C17 — S3, S5; requerido: sí; estado: passed.** Exit 0; paquetes de servicio de jobs y SQLite pasaron (`delegate_jobs 0.156s`, `sqlite 3.769s`). Sin enlace (salida local).

  Comando:
  ```sh
  go test ./internal/project/app/delegate_jobs ./internal/project/adapters/sqlite -count=1
  ```

- **PR3-C18 — S3, S5; requerido: sí; estado: passed.** Exit 0; `gofmt -l` no reportó archivos, `git diff --check` no encontró errores y el diff final se mantiene por debajo de 600 líneas en tres archivos; sin enlace (salida local).

  Comando:
  ```sh
  test -z "$(gofmt -l cmd/pandorx/worker_cmd.go cmd/pandorx/worker_lease_integration_test.go)" && git diff --check && git diff --stat && git diff --numstat && git status --short
  ```

- **PR4-C1 — S1; requerido: sí; estado: passed.** Exit 0: cancelación externa, recuperación tras dos errores SQLite `database is locked`, agotamiento de tres intentos y error permanente sin retry; `ok .../cmd/pandorx 0.697s`. Los errores de contención se inyectan determinísticamente en un decorador sobre SQLite temporal; sin enlace (salida local).

  Comando:
  ```sh
  env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx -run '^(TestExecuteJobExternalCancellationStopsProviderAndCleansUp|TestRenewLeaseRetriesSQLiteContentionUntilSuccess|TestRenewLeaseExhaustsSQLiteContentionBudget|TestRenewLeaseDoesNotRetryPermanentError)$' -count=1 -v
  ```

- **PR4-C2 — S1, S5; requerido: sí; estado: passed.** Exit 0: siete escenarios dirigidos (cancelación externa, lease perdido, fallo de heartbeat, éxito y tres variantes de retry) pasaron tres veces bajo `-race`; `ok .../cmd/pandorx 15.080s`, sin informes de carrera. Sin enlace (salida local).

  Comando:
  ```sh
  env -u PANDORX_DELEGATED_ROLE go test -race ./cmd/pandorx -run '^(TestExecuteJob(ExternalCancellationStopsProviderAndCleansUp|LeaseLossCancelsProviderAndPreservesNewOwner|HeartbeatFailureCancelsProvider|SuccessfulFlowPublishesCompletion)|TestRenewLease(RetriesSQLiteContentionUntilSuccess|ExhaustsSQLiteContentionBudget|DoesNotRetryPermanentError))$' -count=3 -v
  ```

- **PR4-C3 — S1, S5; requerido: sí; estado: passed.** Exit 0: `gofmt -l` y `git diff --check` sin salida/error; `git diff --stat` observó 187 líneas de diff (185 inserciones, 2 eliminaciones) en tres archivos, por debajo del límite de 600. Sin enlace (salida local).

  Comando:
  ```sh
  test -z "$(gofmt -l cmd/pandorx/heartbeat_test.go cmd/pandorx/worker_lease_integration_test.go)" && git diff --check && git diff --stat && git diff --numstat && git status --short
  ```

- **PR4-C4 — S5; requerido: no; estado: not_run.** Se omitió la suite completa de `cmd/pandorx` conforme al alcance explícito de la tarea; no hay exit code, salida ni enlace porque no se ejecutó.

  Comando omitido:
  ```sh
  env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx -count=1
  ```

### S4 — Auditoría de transiciones y efectos

| Operación | Protección observada | Efectos/límite |
|---|---|---|
| `Claim`, `Heartbeat`, `Complete`, `Fail`, `FailProvider`, `Skip`, `ExpireClaimed`, `PauseNeedsInput`, `PauseAwaitingReview` | Mutaciones SQL requieren estado esperado y lease vigente con `claimed_by` y `lease_generation`; `VerifyLease` añade una lectura de los mismos predicados sin renovar. | La lectura previa y Git no forman una transacción común; otro worker puede reclamar justo después de comprobar. |
| `ResumeWithAnswer`, `ResumeInputCheckpoint`, `ResolveSuspendedJob` | Operaciones administrativas limitadas a `needs_input`/`awaiting_review_approval` y campos de checkpoint; esas pausas limpian `claimed_by`/`lease_expires_at`. | No compiten con una ejecución que tenga lease mientras se mantengan esos predicados de estado/suspensión. |
| `Expire` | Operación administrativa sin lease y sin llamada en `cmd`/`internal`; el SQL excluye solo estados terminales, por lo que también podría cambiar un job `running`. | Hallazgo pendiente, no corregido aquí: confirmar contratos/callers externos y restringirla a queued o exigir fencing en una unidad aprobada. |
| Checkpoint, cleanup, eventos y proveedores | El checkpoint verifica lease y deriva un contexto con `worktreeCleanupTimeout`; la causa del contexto del job (incluida pérdida del lease) prevalece. Si el checkpoint vence, el job falla y la estrategia conserva los cambios parciales en branch/patch antes de limpiar según su política; no publica `done`. El resultado terminal se emite solo después de persistencia exitosa; el evento de job antiguo no se emite si falla por lease perdido. | Un timeout puede ocurrir después de un efecto parcial de Git; branch/patch permiten recuperar el cambio, pero SQLite y Git no son atómicos y no se puede revertir un efecto remoto ya aceptado. Los logs/progreso pueden preceder a la pérdida; Unix cancela el grupo gestionado, pero procesos desacoplados pueden escapar; Windows solo cancela el proceso directo. |

En PR1, la integración demuestra que A recibe `ErrLeaseLost`, el proveedor retorna, B conserva estado/propietario/generación/resultado y A no emite evento terminal de job; también demuestra cancelación por error de heartbeat y finalización exitosa. PR2 confirma terminación del padre e hijo en el grupo gestionado Unix y retorno acotado ante un descendiente desacoplado. PR3 verifica propiedad no renovable antes de Git y cancelación/preservación durante Git. PR4 completa la evidencia S1 pendiente de cancelación externa y reintentos: la contención se inyecta sobre SQLite temporal y el proveedor es falso. No se cubren Windows nativo ni efectos remotos aceptados; la limitación de `Expire` sigue pendiente.

## 9. Revisión y memoria

Pendiente de revisión. Contrastar cada criterio pendiente de #2 y #3 con pruebas concretas. La búsqueda de memoria del proyecto no estuvo disponible en este worktree (`pandorx memory search`: database not found); no se registró memoria. PR4 cubre cancelación externa local con proveedor falso, retries por errores SQLite simulados y limpieza del temp dir; no cubre Windows nativo ni revierte/valida efectos remotos aceptados. S3 no ejecutó la prueba nativa de Windows y el hallazgo de `Expire` queda para seguimiento. Si se toma una decisión duradera, registrarla con referencia verificable y anotar aquí su ID y estado; no cerrar un issue solo por haber completado el plan.

### Revisión manual del orquestador

- La revisión automática del linaje `aa08e42d11928b5b` no produjo veredicto: el reviewer `opencode/subq-savant-1.4-free` recibió HTTP 429 por límite de uso. El usuario autorizó revisión manual para continuar. No se representa como aprobación automática de Pandorx; los jobs delegados permanecen en su checkpoint de revisión.
- Se revisaron manualmente los checkpoints y se repitieron: pruebas de integración del worker con `-race -count=3` (exit 0); paquete `cliexec` con `-race` (exit 0); seis pruebas del worker y checkpoint con `-race` (exit 0); paquetes jobs y SQLite (exit 0); cancelación externa y reintentos simulados con `-race -count=3` (exit 0).
- En revisión se detectó que el checkpoint había perdido su timeout; se corrigió en el linaje `bfd7197cfd050814`. El intento de `review request-changes` del linaje `d3b62eb85cd5e0e7` no transmitió el feedback (placeholder literal) y volvió a intentar el reviewer, que falló por el mismo límite. La corrección se delegó de nuevo con feedback explícito.
- Límites: no se probó Windows o macOS en ejecución nativa; en Windows se termina solo el proceso directo. Procesos desacoplados y efectos remotos aceptados no están protegidos por completo. La operación administrativa `Expire` admite estados no terminales sin lease y requiere seguimiento. No se han cerrado #2 ni #3.
- Las ramas están basadas en `origin/develop` y apiladas: `feat/lease-cancellation-tests`, `feat/lease-provider-processes`, `feat/lease-checkpoint-guard`, `feat/lease-cancellation-gates`. No se publicaron ni integraron PRs.
