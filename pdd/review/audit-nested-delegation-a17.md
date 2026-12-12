# Plan: [A17] Auditar y limitar delegación anidada

Status: review

## 1. Descripción y alcance
Auditar y reforzar el límite de delegación anidada sobre develop después de A16. Reconstruir el camino padre-orquestador → Job/worker → propuestas y Jobs hijos, además del native fallback; verificar qué límites ya existen, de dónde proviene la profundidad declarada y si cada entrypoint de creación está realmente protegido. Mantener los agentes hoja: un rol delegado no puede iniciar otra delegación ni reservar otro fallback. Si falta una guarda efectiva, añadirla en el entrypoint antes de abrir la base o reservar recursos. No crear un scheduler, árbol de ejecución, columna de profundidad o coordinador global nuevo. Caracterizar que el padre se pausa/libera su slot antes de despachar hijos y que la admisión existente evita claims por encima de la concurrencia configurada. Sin cerrar issues relacionadas.

Tamaño estimado: M (~100-400 líneas).
Estrategia de entrega: Single PR a `develop`, máximo 600 líneas contra su base inmediata.

## 2. Dependencias previas
- A09 #35 (cerrada): caracterización de admisión y reserva antes del claim.
- A12 #38 (cerrada): auditoría de Job, Attempt y lineage.
- develop actualizado tras A16 PR #109 y PR #110; HEAD inicial 9ccb5c5.

## 3. Specs numeradas
- **S1**: S1 — Reconstruir las rutas anidadas — Documentar los callers y persistencia de delegate, worker, propuestas/job children y native fallback. Separar Job padre, batch, Jobs hijos, lineage y reservas; citar símbolos y pruebas existentes.
- **S2**: S2 — Verificar límites y confianza de profundidad — Comprobar las guardas de rol delegado en cada comando que crea trabajo, la validación de Depth en native fallback y si Depth es un dato confiable o autodeclarado. Registrar qué ruta evita recursión y cualquier entrypoint que pueda eludirla.
- **S3**: S3 — Hacer cumplir agentes hoja — Preservar el límite aprobado de que un agente delegado no inicia trabajo descendiente. Añadir una prueba de comando para native-fallback begin con rol delegado y Depth=0; si la auditoría confirma que el entrypoint carece de guarda, aplicar requireParentOrchestrator antes de leer/escribir estado. El orquestador raíz autorizado debe conservar el flujo de fallback.
- **S4**: S4 — Verificar progreso sin deadlock — Probar/documentar que el Job padre está pausado en needs_input y libera su slot antes de encolar Jobs hijos; comprobar que la admisión existente limita claims al concurrency configurado. No introducir reservas ni límites globales nuevos.

## 4. Contrato de entrada
Develop en 9ccb5c5 tras A16; política de agentes hoja de la guía del repositorio; comandos job children y native-fallback; SQLite y sesiones host temporales en pruebas.

## 5. Contrato de salida
PDD con mapa de rutas, límites confirmados y evidencia; pruebas dirigidas de rechazo de delegación recursiva y despacho de hijos sin retener el slot del padre; cambio mínimo de guard si el análisis confirma el hueco. Sin cambios de esquema ni política global de concurrencia.

## 6. Seguridad y resiliencia
Las pruebas verifican que los roles delegados no puedan iniciar otro trabajo y que el fallback raíz preserve autorización y evidencia. Rechazo antes de mutar el store; no se confía en profundidad autodeclarada como único control.
- Destructive Testing Plan:
  Usar workspace, SQLite, sesiones y providers efímeros en t.TempDir(); providers bloqueables/fakes; ninguna llamada a proveedores reales ni ejecución contra jobs o datos del usuario. Verificar que una solicitud rechazada no deja reservas ni Jobs.

## 7. Archivos afectados
- `cmd/pandorx/native_fallback_cmd.go`
- `cmd/pandorx/native_fallback_cmd_test.go`
- `cmd/pandorx/delegated_guard_test.go`
- `cmd/pandorx/job_children_test.go`
- `cmd/pandorx/worker_cmd_test.go`
- `pdd/progress/audit-nested-delegation-a17.md`
- `pdd/tasks/audit-nested-delegation-a17.md`

## 8. Evidencia de aprobación y delegación

- Plan aprobado por el usuario para ejecución con Pandorx; reviewer automático no autorizado.
- Base: rama `plan/a17-nested-delegation` desde `develop` en `9ccb5c5`.
- Política efectiva consultada con `pandorx delegation status`: `allowed=true`, ámbito `global`.
- Se confirmó que no había jobs `queued` en la cola del proyecto antes de iniciar el worker.
- Job Pandorx: `job-1797042956071765109`; linaje `3ea15a8a0e476b90`; implementer Junie, modelo `junie/junie-lite`. La primera tentativa falló antes de implementar porque la rama base no existía en origin; se publicó la base y la segunda tentativa completó el encargo.
- Revisión automática no ejecutada; el usuario eligió revisión manual porque el agente reviewer no está disponible.
- Preflight del plan: `pandorx task show 'audit-nested-delegation-a17' --workspace '/home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-harness/pandorx.db' --json` salió 0; devolvió `status=progress` y los requisitos S1–S4 y Section 7 usados aquí.
- Memoria del proyecto: `pandorx memory search 'native fallback requireParentOrchestrator delegated role Depth command guard before SQLite' --workspace '/home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-harness/pandorx.db' --source memory` salió 0 con cinco resultados; la coincidencia A01 resume estado SQLite/lease/eventos, pero no aporta una decisión específica para este guard.

### Auditoría S1–S4

- **S1 — Callers y persistencia:** `cmd/pandorx/delegate_cmd.go:newDelegateCmd` protege `delegate` y llama a `runDelegate`; `internal/orchestration/app/delegate/service.go:Service.Execute` escribe jobs en el store y, para grupos aprobados, asigna `GroupID` y claves de idempotencia. `cmd/pandorx/worker_cmd.go:newWorkerCmd` compone `runOnce`/`runContinuously` con `workerpool.Pool`. La respuesta del agente llega a `worker_cmd.go:executeJob`; `needs_input` llama a `PauseNeedsInput`. `job_children.go:newJobChildrenCmd` lee la propuesta guardada en la pregunta del padre, autoriza el batch, encola un job por unidad y luego valida resultados terminales antes de reanudar el padre. El batch es el `GroupID`; los jobs y sus lineages siguen siendo registros separados. El overflow saturado es otra ruta: `native_fallback/overflow.go:Overflow.Divert` inserta una reserva directamente mediante `Store.Reserve`; el fallback de proveedor no disponible usa el comando `native-fallback begin` y `native_fallback.Service.Begin`.
- **S2 — Guardia y confianza de Depth:** `cliexec.Run` propaga `PANDORX_DELEGATED_ROLE` desde el contexto del rol. `delegate`, `worker`, `job answer`, `job children`, la respuesta de `job watch` y la reanudación de revisión ya consultan `requireParentOrchestrator`. Antes de este cambio, `native-fallback begin` no lo hacía: el JSON de `NativeFallbackRequest` proporciona `Depth`, y `Service.Begin` solo comprueba `Depth == 0` después de que el CLI abre SQLite. Por tanto `Depth` es autodeclarado y no prueba que el proceso sea el orquestador raíz. `native-fallback begin` ahora aplica la guarda antes de llamar a `runNativeFallback`; `finish` y `status` no crean trabajo y permanecen disponibles.
- **S3 — Agentes hoja:** una reproducción con `PANDORX_DELEGATED_ROLE=implementer`, `Depth=0` y policy autorizada reservó antes de la guarda (`state=reserved`). La regresión final exige rechazo de rol y ausencia del archivo SQLite de workspace. El flujo raíz permanece cubierto por `TestNativeFallbackHostHandoff`, que reserva, finaliza y registra evidencia.
- **S4 — Pausa, slot y concurrencia:** `DelegateJobRepositorySQLite.PauseNeedsInput` transiciona a `needs_input` y borra `claimed_by`/`lease_expires_at`. `job_children_test.go:TestJobChildrenApprovalReleasesParentSlotAndReusesBatch` ahora comprueba ese estado sin lease, comprueba que un hijo puede reclamar el único slot, y reanuda el padre solo después de completar el hijo. `worker_cmd_test.go:TestWorkerRunOnceAdmissionConcurrency` ejercita concurrencias 1 y 3; la concurrencia máxima observada no excede la configurada. Sin cambios de esquema ni límites globales.

### Verificación

Cada fila es una ejecución independiente. Los comandos locales no generaron un enlace de log durable (`—`).

| Check (spec) | Required | Comando / CI job | Exit / resultado | Salida observada | State | Link |
|---|---|---|---|---|---|---|
| Reproducción pre-fix (S3) | Sí | `go test ./cmd/pandorx -run '^TestNativeFallbackBeginRejectsDelegatedAgentBeforeOpeningDatabase$' -count=1` | 1, esperado antes del fix | El test informó `expected delegated-role rejection, got <nil>` y la salida del comando contenía `"state": "reserved"`; se reprodujo el hueco con `Depth=0`. | passed | — |
| Retest enfocado (S3, S4) | Sí | `go test ./cmd/pandorx -run '^(TestNativeFallbackHostHandoff|TestNativeFallbackBeginRejectsDelegatedAgentBeforeOpeningDatabase|TestDelegatedRolesCannotCreateWork|TestJobChildrenApprovalReleasesParentSlotAndReusesBatch|TestWorkerRunOnceAdmissionConcurrency)$' -count=1` | 0 | `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 0.740s` | passed | — |
| Primera suite Go (S1–S4) | Sí | `go test ./...` | 1 | `cmd/pandorx` falló porque el proceso heredó el rol implementer; otros paquetes pasaron o no tenían tests. | failed | — |
| Suite Go en contexto raíz (S1–S4) | Sí | `PANDORX_DELEGATED_ROLE= go test ./...` | 0 | `cmd/pandorx` pasó en `109.453s`; todos los demás paquetes pasaron o indicaron `[no test files]`. | passed | — |
| Formato Go | No | `gofmt -d cmd/pandorx/native_fallback_cmd.go cmd/pandorx/native_fallback_cmd_test.go cmd/pandorx/job_children_test.go` | 0 | Sin salida; los tres archivos están formateados. | passed | — |
| Higiene del diff (T4) | Sí | `git diff --check` | 0 | Sin salida; no se detectaron errores de whitespace. | passed | — |
| Límite de tamaño (T4) | Sí | `git diff --stat 9ccb5c5 && git diff --numstat 9ccb5c5` | 0 | `5 files changed, 150 insertions(+)`; el cambio medido queda por debajo de 600 líneas. | passed | — |
| Rutas permitidas (T4) | Sí | `git diff --name-only 9ccb5c5` | 0 | `cmd/pandorx/job_children_test.go`, `cmd/pandorx/native_fallback_cmd.go`, `cmd/pandorx/native_fallback_cmd_test.go`, `pdd/progress/audit-nested-delegation-a17.md`, `pdd/tasks/audit-nested-delegation-a17.md`; todas pertenecen a Section 7. | passed | — |
| CI | No | Job CI: ninguno ejecutado desde este worktree | No aplica | No se inició CI; se ejecutó la suite Go local completa. | not_run | — |

## 9. Revisión manual

- Inspección manual del diff contra `develop` en commit `34ba5e8`: la guarda de `native-fallback begin` ocurre antes de `runNativeFallback` y por tanto antes de abrir la base SQLite del workspace; `finish` y `status` conservan su comportamiento. La prueba de regresión usa un workspace temporal, política autorizada, rol `implementer` y `Depth=0`; verifica rechazo y que no se cree la DB de workspace. La prueba existente confirma que el flujo raíz de fallback sigue funcionando.
- S4 conserva el límite ya aprobado: el padre debe quedar en `needs_input` sin owner/lease antes de que el hijo reclame el único slot; la prueba valida esa liberación y reanudación. No se introducen límites globales ni cambios de esquema.
- Hallazgos bloqueantes: ninguno. Límite documentado: esta guarda identifica procesos Pandorx delegados mediante `PANDORX_DELEGATED_ROLE`; `Depth` sigue siendo autodeclarado para otras superficies de host-native y no se presenta como una frontera de seguridad universal.
- Verificación del implementer: `PANDORX_DELEGATED_ROLE= go test ./...` pasó; las pruebas dirigidas, formato, `git diff --check` y tamaño pasaron. CI no ejecutado. Reviewer automático no ejecutado por decisión del usuario.
