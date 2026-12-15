# Plan: A28.2 — Named pipes Windows para IPC local de Jobs

Status: progress

## 1. Descripción y alcance
A28.2 completa la suscripción IPC local de Jobs en Windows, reutilizando A24/A25 y el cliente/cursor durable A28.1b. #54 sigue siendo la issue paraguas y permanece abierta hasta validar conexión, reconexión y cursor en Linux, macOS y Windows nativos.

Tamaño estimado: XL (aprox. 900–1.200 líneas totales, repartidas en cuatro PRs). No se entrega como un solo diff.

**Estrategia de entrega: Stacked PRs**

1. **PR1a → `develop` — Cliente compartido** (objetivo ≤400 líneas; máximo 600): extraer la sesión del cliente sobre un stream inyectable, conservar el adaptador Unix y probar el cliente compartido. No añade transporte Windows ni documentos PDD.
2. **PR1b → rama de PR1a — Broker compartido** (objetivo ≤400 líneas; máximo 600): extraer el servicio/dispatcher del broker sobre conexiones inyectables y conservar el adaptador/endpoint Unix y sus pruebas; incluye las actualizaciones PDD de la división y evidencia.
3. **PR2 → `develop` actualizado — Store de cursor Windows** (objetivo ≤400 líneas; máximo 600): hacer portable el store y añadir creación/validación de archivos con ACL Windows explícita, las pruebas nativas del cursor y extender el job existente `job-stdio` para ejecutar `TestJobWindowsCursor.*` en `windows-latest`. No añade named pipe.
4. **PR3 → rama de PR2 — Transporte Windows** (objetivo ≤400 líneas; máximo 600): broker/cliente named pipe, DACL explícita, rechazo remoto y pruebas de integración Windows; ampliar el mismo job `job-stdio` con los tests de named pipe, sin duplicar runner, además de documentación. Tras cada merge se rebasea la rama siguiente sobre la base real y se vuelve a medir con `pandorx pdd pr-size`.

Las estimaciones son iniciales. Si un PR proyecta más de 600 líneas, detenerse antes de ampliar el cambio y proponer una subdivisión adicional sin reducir criterios de aceptación.

La propuesta de biblioteca es `github.com/Microsoft/go-winio` v0.6.4 para `net.Listener`, `net.Conn`, SDDL y dial con contexto, condicionada a pruebas nativas de cancelación/cierre, ACL y rechazo remoto. Si una garantía necesaria no se puede verificar con esa API, detener PR3 y presentar la evidencia antes de sustituirla por llamadas Win32 directas. No incorporar una dependencia diferente sin documentarla en la evidencia del PR.

## 2. Dependencias previas
- #136: store durable del cursor; #137: cliente Unix y reconexión.
- A24 (#50), A25 (#51) y A27 (#53).
- Issue #54 permanece abierta; este plan cubre la pieza Windows restante de A28.
- Decisión A27: límite de confianza por cuenta del sistema operativo. No se promete aislamiento entre procesos de la misma cuenta. Windows puede usar el SID de inicio de sesión para restringir otras sesiones, pero esa garantía no se añade salvo que la caracterización demuestre que la cuenta aprobada la requiere.

## 3. Specs numeradas
- **S1 — Núcleo compartido de transporte.** Extraer el protocolo/sesión del cliente y el despacho/servicio del broker para que acepten streams y transportes inyectables. Mantener socket Unix en Linux/macOS sin cambios en A25, límites, orden, cursor, backpressure, cancelación o cierre no mutante. No copiar el JSON-RPC, el framing ni el feed.
- **S2 — Cursor durable Windows.** Reutilizar identidad y formato existentes: workspace y DB canónicos, Job, protocolo/versión y filtro. En Windows, crear y verificar el archivo y su directorio con owner y DACL restringidos a la cuenta autorizada; no tratar `os.Chmod` como control de ACL. Rechazar rutas reparse/symlink, DACL/owner inesperados, corrupción y fallos de lectura/escritura/sync. Mantener la semántica at-least-once: confirmar solo tras aceptar el evento; nunca reiniciar silenciosamente a cursor cero.
- **S3 — Named pipe local y opt-in.** Añadir cliente y broker Windows por named pipe al núcleo compartido. Aplicar DACL explícita al crear la primera instancia, permitir el principal local acordado y configurar rechazo de clientes remotos. Usar solo los derechos necesarios para leer/escribir; no conceder a clientes `FILE_CREATE_PIPE_INSTANCE`. Si la creación, ACL, principal o rechazo remoto no se puede establecer/verificar, fallar cerrado y cerrar el endpoint.
- **S4 — Ciclo de vida y recursos.** Fijar workspace/DB al iniciar el broker, mantener el límite de conexiones, deadlines y buffers del broker existente, reconectar desde el último cursor confirmado, conservar redelivery en fallo parcial y hacer que cancelación/EOF solo cierre la sesión, sin mutar el Job.
- **S5 — Evidencia Windows nativa.** Probar en `windows-latest` conexión autorizada, rechazo de acceso fuera de la DACL cuando sea representable, DACL efectiva, rechazo remoto por el transporte, reconexión/reinicio, orden/gaps, redelivery, cierre/cancelación no mutante, frames y límites, cliente lento y compatibilidad A25. Reutilizar el job `job-stdio` cuya matriz ya incluye `windows-latest`: PR2 añade `TestJobWindowsCursor.*` y PR3 amplía el mismo regex con los tests de named pipe; no crear un runner/job duplicado.

## 4. Contrato de entrada
- Contrato A25: `jobs/subscribe`, `jobs/event`, cursores globales exclusivos, NDJSON y semántica de `jobs/answer` existente.
- Broker Unix actual: `cmd/pandorx/job_unix_broker.go`, `job_unix_endpoint.go`; cliente y sesión están en `job_unix_client.go`; el cursor está en `job_cursor_store.go` y hoy ese store usa modos/UID Unix.
- `job_unix_unsupported.go` deja el broker deshabilitado en Windows.
- El runtime debe seguir opcional y de arranque explícito. El transporte no crea daemon, no altera el ciclo de vida del Job y no cambia SQLite.

## 5. Contrato de salida
- Los tres sistemas (Linux, macOS, Windows) pueden ejecutar el broker local opt-in y el cliente que reconecta desde un cursor durable.
- Unix usa sus adaptadores actuales; Windows usa named pipe y ACL explícita para la cuenta local acordada, con rechazo remoto.
- A25 y la identidad/semántica del cursor son comunes. Ningún payload de evento se persiste.
- No se incluye UI, named pipe remoto, aislamiento de procesos de la misma cuenta, servicio automático ni migración de esquema.

## 6. Seguridad y resiliencia
- No aceptar la ACL predeterminada de Windows: la documentación de Microsoft advierte que la DACL predeterminada concede lectura a `Everyone` y a usuarios anónimos. La DACL debe ser explícita y comprobada.
- Rechazar clientes remotos con el flag nativo `PIPE_REJECT_REMOTE_CLIENTS`, además de la DACL. La DACL debe evitar conceder `FILE_CREATE_PIPE_INSTANCE` a clientes; probar los derechos de acceso efectivos.
- La garantía es acceso de la cuenta local autorizada. SID de cuenta no significa identidad de ejecutable ni defensa contra procesos hostiles de la misma cuenta. Documentar el límite y no afirmar aislamiento por sesión.
- La implementación debe evitar aceptar un pipe preexistente no creado por el proceso: creación exclusiva, error ante nombre ocupado y limpieza solo del handle/instancia propia.
- **Destructive Testing Plan:** usar nombres de pipe efímeros, handles/ACL y archivos temporales, procesos de prueba, DB/Jobs sintéticos y `t.TempDir`. Nunca cambiar ACL, pipes, DBs o perfiles reales del usuario.

## 7. Archivos afectados

**PR1a — Núcleo de cliente, contra `develop`:**
- `cmd/pandorx/job_subscription_client.go` (nuevo núcleo de sesión)
- `cmd/pandorx/job_unix_client.go` (adaptador Unix sobre núcleo común)
- `cmd/pandorx/job_unix_client_test.go`

**PR1b — Núcleo de broker, apilado sobre PR1a:**
- `cmd/pandorx/job_subscription_broker.go` (nuevo servidor de sesión genérico)
- `cmd/pandorx/job_unix_broker.go` (adaptador Unix sobre servidor común)
- `cmd/pandorx/job_unix_endpoint.go` (adaptador de listener Unix)
- `cmd/pandorx/job_unix_broker_test.go`
- `pdd/progress/local-job-ipc-windows-a28-2.md` (evidencia de ambas unidades)
- `pdd/tasks/local-job-ipc-windows-a28-2.md` (alcance y división de unidades)

**PR2 — Cursor Windows, contra el `develop` que integra PR #139/#140; incluye `cmd/pandorx/job_cursor_store_unix.go` y `.github/workflows/ci.yml`:**
- `cmd/pandorx/job_cursor_store.go` (identidad/formato comunes y límites por plataforma)
- `cmd/pandorx/job_cursor_store_windows.go` (nuevo, ACL/owner/reparse)
- `cmd/pandorx/job_cursor_store_windows_test.go` (nuevo)
- `cmd/pandorx/job_cursor_store_test.go`

**PR3 — Named pipe Windows, apilado sobre PR2:**
- `cmd/pandorx/job_windows_endpoint.go` (nuevo listener, DACL y rechazo remoto)
- `cmd/pandorx/job_windows_broker.go` (nuevo broker Windows)
- `cmd/pandorx/job_windows_client.go` (nuevo dialer/cliente Windows)
- `cmd/pandorx/job_unix_unsupported.go` (conservar el stub solo para plataformas no soportadas)
- `cmd/pandorx/job_windows_ipc_test.go` (nuevo suite nativo)
- `.github/workflows/ci.yml` (job de pruebas en `windows-latest`)
- `docs/architecture/job-subscription-local-ipc-v1.md` (matriz, garantías y operación Windows)
- `pdd/progress/local-job-ipc-windows-a28-2.md` (evidencia al iniciar implementación)

Si la inspección de T1 requiere otra ruta, detenerse y actualizar este plan antes de editar producción. Los documentos PDD se incluyen en PR1b, que registra los resultados medidos y la evidencia de PR1a y PR1b.

## 8. Verificación y evidencia

| Especificación | Estado | Verificación / evidencia |
|---|---|---|
| S1–S5 contexto del repo | passed | Inspeccionados `job_unix_client.go`, `job_unix_broker.go`, `job_unix_endpoint.go`, `job_cursor_store.go`, `job_unix_unsupported.go`, `job_cmd.go`, CI y docs en `origin/develop` `5952a48`. Confirmado que las implementaciones Unix son platform-tagged y el store valida UID/modos Unix. |
| S5 workflow actual | passed | `.github/workflows/ci.yml`: la matriz `build` incluye `windows-latest`, pero el job `Run focused STDIO tests` corre solo Linux/macOS; se requiere job de tests Windows. |
| S3 biblioteca candidata | passed | La fuente etiquetada `go-winio v0.6.4` expone `PipeConfig.SecurityDescriptor`, conversión SDDL, `ListenPipe` y dial con contexto; su listener configura `FILE_PIPE_REJECT_REMOTE_CLIENTS`. Condición: confirmar en Windows la versión fijada, cierre/cancelación, DACL efectiva, acceso mínimo y manejo de nombre ocupado antes de adoptarla. |
| S3 seguridad de Windows | passed | Microsoft documenta que una named pipe con descriptor nulo hereda una DACL que permite lectura a `Everyone` y anónimos; recomienda DACL explícita y describe el logon SID para separar sesiones. El plan mantiene la decisión aprobada de frontera por cuenta y documenta el límite por sesión. |
| S1 pruebas dirigidas Unix | passed | `go test ./cmd/pandorx -run '^(TestJobStdioUnixClient.*|TestJobUnixBroker.*|TestJobSubscriptionClient.*|TestListenJobUnixEndpoint.*)' -count=1 -timeout 3m` pasó en 3.343s en Linux. |
| S5 pruebas nativas Windows | not_run | Requieren implementación y `windows-latest`; no se afirma que cross-compilation sustituya la ejecución nativa. |

### Registro de replanificación y ejecución

| Check | Specs | Requerido | Comando/job (código) | Estado | Salida observada | Enlace |
|---|---|---|---|---|---|---|
| Pruebas Unix dirigidas | S1, S4 | sí | `go test ./cmd/pandorx -run '^(TestJobStdioUnixClient.*|TestJobUnixBroker.*|TestJobSubscriptionClient.*|TestListenJobUnixEndpoint.*)' -count=1 -timeout 3m` (0) | passed | Suite seleccionada pasó en 3.343s. | Sin enlace persistente disponible. |
| Primer intento de pruebas Unix | S1, S4 | sí | `gofmt -w cmd/pandorx/job_subscription_client.go cmd/pandorx/job_subscription_broker.go cmd/pandorx/job_unix_client.go cmd/pandorx/job_unix_broker.go cmd/pandorx/job_unix_endpoint.go cmd/pandorx/job_unix_client_test.go && go test ./cmd/pandorx -run '^(TestJobStdioUnixClient.*|TestJobUnixBroker.*|TestJobSubscriptionClient.*|TestListenJobUnixEndpoint.*)' -count=1 -timeout 3m` (1) | failed | Falló compilación por import `fmt` sin uso en `job_unix_broker.go`; se eliminó y el siguiente intento pasó. | Sin enlace persistente disponible. |
| Compilación cruzada Windows | S1–S5 | no | `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c -o cmd/pandorx/a28-windows.test.exe ./cmd/pandorx && rm cmd/pandorx/a28-windows.test.exe` (0) | passed | Compiló el binario de pruebas Windows; no demuestra ejecución nativa. | Sin enlace persistente disponible. |
| Validación de whitespace | S1 | sí | `git diff --check` (0) | passed | Sin errores. | Sin enlace persistente disponible. |
| Validación PDD | S1–S5 | sí | `pandorx pdd doctor` (0) | passed | `No stale items found.` | Sin enlace persistente disponible. |
| Lectura del PDD vigente | S1–S5 | sí | `pandorx pdd read local-job-ipc-windows-a28-2` (0) | passed | El PDD leído estaba en `progress` y describía el plan de tres PRs antes de esta actualización. | Sin enlace persistente disponible. |
| Tamaño del checkpoint combinado | S1 | sí | `pandorx pdd pr-size --base origin/develop --head HEAD` (1) | failed | `+608 -298, 906/600 counted lines`; el checkpoint ya contiene cliente y broker juntos. | Sin enlace persistente disponible. |
| Estimación anterior PR1a con PDD | S1 | sí | `git diff --numstat origin/develop -- cmd/pandorx/job_subscription_client.go cmd/pandorx/job_unix_client.go cmd/pandorx/job_unix_client_test.go pdd/progress/local-job-ipc-windows-a28-2.md pdd/tasks/local-job-ipc-windows-a28-2.md` (0) | inconclusive | El desglose previo suma 651 líneas e incluía los dos PDD; no era una medición `pr-size` de un head independiente y queda superado por el reempaquetado aprobado. | Sin enlace persistente disponible. |
| Primer head PR1a con PDD heredados | S1 | sí | `pandorx pdd pr-size --base origin/develop --head 317599f` (1) | failed | `+443 -183, 626/600 counted lines`; el head heredaba los PDD de `1c4686d`, así que no respetaba el alcance cliente sin documentos. Se reubicó la secuencia sobre `origin/develop`. | Sin enlace persistente disponible. |
| PR1a final | S1 | sí | `pandorx pdd pr-size --base origin/develop --head 9bd3081` (0) | passed | `+304 -183, 487/600 counted lines`; supera la recomendación de 400, pero respeta el máximo estricto de 600. | Sin enlace persistente disponible. |
| Estimación anterior PR1b | S1 | sí | `git diff --numstat origin/develop -- cmd/pandorx/job_subscription_broker.go cmd/pandorx/job_unix_broker.go cmd/pandorx/job_unix_endpoint.go cmd/pandorx/job_unix_broker_test.go` (0) | inconclusive | El desglose previo suma 280 líneas de código; no incluía los PDD ni era una medición `pr-size` de una base/head independiente. | Sin enlace persistente disponible. |
| PR1b final | S1 | sí | `pandorx pdd pr-size --base 9bd3081 --head HEAD` (0) | passed | `+334 -115, 449/600 counted lines`; supera la recomendación de 400, pero respeta el máximo estricto de 600. Incluye broker y ambos PDD. | Sin enlace persistente disponible. |
| Base de memoria local | S1–S5 | no | `pandorx memory search "A28.2 local IPC Windows plan split PRs shared broker client cursor store"` (1) | inconclusive | CLI informó que no existe la base del proyecto para este worktree; se usa la decisión explícita del usuario y el PDD aprobado. | Sin enlace persistente disponible. |
| Base actual tras integrar PR #139/#140 | S1, S2, S5 | sí | `git rev-parse origin/develop && git log origin/develop -6 --oneline` (0) | passed | `origin/develop=fa67849d5a5378457995b85c079b319208002db9`; commits recientes incluyen PR #139 (`402f08d`) y PR #140 (`fa67849`). `job_subscription_broker.go`, adaptadores Unix, CI y ambos PDD existen en esa base. | Sin enlace persistente disponible. |
| CI Windows del cursor previo a la corrección por handle | S2, S5 | sí | GitHub Actions run 49449988929, job 152220773407, `job stdio (windows-latest)` (1); `gh run view 49449988929 --repo yan2005dris-afk/pandorx-harness --job 152220773407 --log | tail -n 100` (0) | failed | El job ejecutó `go test` y falló en `TestJobWindowsCursorStorePersistsAtomicCursorAndScopes`, `job_cursor_store_windows_test.go:50`: `replace durable job cursor: Access is denied.` El run anterior 49438711090/job 152182332493 falló, pero sus logs no estuvieron disponibles y permanece inconclusive. Microsoft indica que `GetNamedSecurityInfo` por nombre no gestiona carreras; fuente: https://learn.microsoft.com/windows/win32/api/aclapi/nf-aclapi-getnamedsecurityinfow. | https://github.com/yan2005dris-afk/pandorx-harness/actions/runs/49449988929/job/152220773407; https://github.com/yan2005dris-afk/pandorx-harness/actions/runs/49438711090/job/152182332493. |
| CI Windows tras verificación por handle | S2, S5 | sí | GitHub Actions run 49455729184, job 152240124267, `job stdio (windows-latest)` (1) | failed | Reprodujo `TestJobWindowsCursorStorePersistsAtomicCursorAndScopes`, línea 50, con `replace durable job cursor: Access is denied.` El job focalizado Linux, macOS, builds de tres SO y lint/vet pasaron; el test completo de Ubuntu seguía en ejecución al consultar. Se confirmó que la escritura usaba `MoveFileExW`; Microsoft documenta `ReplaceFileW` para reemplazar y que abre el destino compartiendo lectura/escritura/borrado. Se cambió el reemplazo existente a `ReplaceFileW`, manteniendo `MoveFileExW` para la primera escritura. | https://github.com/yan2005dris-afk/pandorx-harness/actions/runs/49455729184/job/152240124267; https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-replacefilew; https://learn.microsoft.com/en-us/windows/win32/fileio/moving-and-replacing-files. |
| Tamaño PR2 (HEAD y snapshot completo) | S2, S5 | sí | `pandorx pdd pr-size --base origin/develop --head HEAD`; REST PR #142 additions/deletions tras publicar (0) | failed | El commit publicado previo reportó `+633 -65, 698/600`; el contador de GitHub debe confirmarse tras actualizar la rama. Excede el límite por autorización expresa del usuario solo para PR #142 el 2026-12-15. Historial previo conservado: `+594 -58, 652/600` y `+560 -48, 608/600` excedieron el límite; `547/600` correspondía a otra base. | https://github.com/yan2005dris-afk/pandorx-harness/pull/142. |
| Suite focalizada Linux tras reaplicar PR2 | S2, S4 | sí | Anterior: `GOTMPDIR=/tmp/junie-session-261214-162546-ukgs TMPDIR=/tmp/junie-session-261214-162546-ukgs TEMP=/tmp/junie-session-261214-162546-ukgs go test ./cmd/pandorx -run '^(TestJobStdioCursorStore|TestJobStdioUnixClient.*|TestJobUnixBroker.*|TestJobSubscriptionClient.*|TestListenJobUnixEndpoint.*|TestJobWindowsCursor.*)$' -count=1 -timeout 3m` (0); pre-fix: `GOTMPDIR=/tmp/junie-session-261214-211951-v3k2 TMPDIR=/tmp/junie-session-261214-211951-v3k2 TEMP=/tmp/junie-session-261214-211951-v3k2 go test ./cmd/pandorx -run '^(TestJobStdioCursorStore|TestJobStdioUnixClient.*|TestJobUnixBroker.*|TestJobSubscriptionClient.*|TestListenJobUnixEndpoint.*|TestJobWindowsCursor.*)$' -count=1 -timeout 3m` (1); reproducción directa: `go test ./cmd/pandorx -run '^(TestJobStdioCursorStore|TestJobStdioUnixClient.*|TestJobUnixBroker.*|TestJobSubscriptionClient.*|TestListenJobUnixEndpoint.*|TestJobWindowsCursor.*)$' -count=1 -timeout 3m` (1); post-fix: `go test ./cmd/pandorx -run '^(TestJobStdioCursorStore|TestJobStdioUnixClient.*|TestJobUnixBroker.*|TestJobSubscriptionClient.*|TestListenJobUnixEndpoint.*|TestJobWindowsCursor.*)$' -count=1 -timeout 3m` (0) | passed | Anterior: `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 3.073s`; ambos intentos pre-fix fallaron al compilar en `job_cursor_store.go:100:15`, `undefined: readCursorFile`, antes de ejecutar tests; post-fix: `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 3.057s`. Los tests Windows no se ejecutan en Linux por build tag. | Sin enlace persistente disponible. |
| Suite focalizada Linux con race | S2, S4 | sí | Anterior: `GOTMPDIR=/tmp/junie-session-261214-162546-ukgs TMPDIR=/tmp/junie-session-261214-162546-ukgs TEMP=/tmp/junie-session-261214-162546-ukgs go test -race ./cmd/pandorx -run '^(TestJobStdioCursorStore|TestJobStdioUnixClient.*|TestJobUnixBroker.*|TestJobSubscriptionClient.*|TestListenJobUnixEndpoint.*|TestJobWindowsCursor.*)$' -count=1 -timeout 3m` (0); pre-fix: `GOTMPDIR=/tmp/junie-session-261214-211951-v3k2 TMPDIR=/tmp/junie-session-261214-211951-v3k2 TEMP=/tmp/junie-session-261214-211951-v3k2 go test -race ./cmd/pandorx -run '^(TestJobStdioCursorStore|TestJobStdioUnixClient.*|TestJobUnixBroker.*|TestJobSubscriptionClient.*|TestListenJobUnixEndpoint.*|TestJobWindowsCursor.*)$' -count=1 -timeout 3m` (1); post-fix: `go test -race ./cmd/pandorx -run '^(TestJobStdioCursorStore|TestJobStdioUnixClient.*|TestJobUnixBroker.*|TestJobSubscriptionClient.*|TestListenJobUnixEndpoint.*|TestJobWindowsCursor.*)$' -count=1 -timeout 3m` (0) | passed | Anterior: `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 5.078s`; pre-fix: build falló en `job_cursor_store.go:100:15`, `undefined: readCursorFile`; post-fix: `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 4.964s`. | Sin enlace persistente disponible. |
| `go vet` focalizado | S2 | sí | Anterior: `GOTMPDIR=/tmp/junie-session-261214-162546-ukgs TMPDIR=/tmp/junie-session-261214-162546-ukgs TEMP=/tmp/junie-session-261214-162546-ukgs go vet ./cmd/pandorx` (0); pre-fix: `GOTMPDIR=/tmp/junie-session-261214-211951-v3k2 TMPDIR=/tmp/junie-session-261214-211951-v3k2 TEMP=/tmp/junie-session-261214-211951-v3k2 go vet ./cmd/pandorx` (1); post-fix: `go vet ./cmd/pandorx` (0) | passed | Anterior: stdout/stderr vacíos; pre-fix: `vet: cmd/pandorx/job_cursor_store.go:100:15: undefined: readCursorFile`; post-fix: stdout/stderr vacíos. | Sin enlace persistente disponible. |
| Cross-compile Windows | S2 | sí | Anterior: `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 GOTMPDIR=/tmp/junie-session-261214-162546-ukgs TMPDIR=/tmp/junie-session-261214-162546-ukgs TEMP=/tmp/junie-session-261214-162546-ukgs go test -c -o /tmp/junie-session-261214-162546-ukgs/a28-cursor-windows-rebased.test.exe ./cmd/pandorx` (0); pre-fix: `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 GOTMPDIR=/tmp/junie-session-261214-211951-v3k2 TMPDIR=/tmp/junie-session-261214-211951-v3k2 TEMP=/tmp/junie-session-261214-211951-v3k2 go test -c -o /tmp/junie-session-261214-211951-v3k2/a28-cursor-windows-rebased.test.exe ./cmd/pandorx && rm /tmp/junie-session-261214-211951-v3k2/a28-cursor-windows-rebased.test.exe` (0); post-fix: `out=/tmp/junie-session-261214-213221-qmho/a28-cursor-windows.test.exe; GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c -o "$out" ./cmd/pandorx; result=$?; if [ -f "$out" ]; then rm "$out"; fi; exit "$result"` (0) | passed | Los tres compilaron; los binarios temporales se eliminaron. La compilación no ejecuta ACL, owner ni filesystem nativos. | Sin enlace persistente disponible. |
| Formato y whitespace del cambio reaplicado | S2, S5 | sí | Anterior: `gofmt -w cmd/pandorx/job_cursor_store.go cmd/pandorx/job_cursor_store_unix.go cmd/pandorx/job_cursor_store_windows.go cmd/pandorx/job_cursor_store_windows_test.go && git diff --check` (0); pre-fix: `git diff --check` (0); post-fix: `gofmt -d cmd/pandorx/job_cursor_store.go cmd/pandorx/job_cursor_store_unix.go cmd/pandorx/job_cursor_store_windows.go cmd/pandorx/job_cursor_store_windows_test.go` (0); `git diff --check` (0) | passed | Todas las ejecuciones pasaron sin diferencias de formato ni errores de whitespace. | Sin enlace persistente disponible. |
| Verificaciones locales tras el fix por handle | S2, S4, S5 | sí | `go test ./cmd/pandorx -run '^(TestJobStdioCursorStore|TestJobStdioUnixClient.*|TestJobUnixBroker.*|TestJobSubscriptionClient.*|TestListenJobUnixEndpoint.*|TestJobWindowsCursor.*)$' -count=1 -timeout 3m`; mismo comando con `-race`; `go vet ./cmd/pandorx`; `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c -o /tmp/pandorx-a28-2-checks/a28-cursor-windows.test.exe ./cmd/pandorx`; `gofmt -d ...`; `git diff --check` | passed | Suite focalizada Linux 3.077s; race 4.939s; vet y cross-compile exit 0; gofmt sin diferencias y diff-check sin errores. El lector Windows nativo sigue pendiente de CI. | Sin enlace persistente disponible. |
| CI Windows con `ReplaceFileW` | S2, S5 | sí | GitHub Actions run 49456615619, job 152243124133, `job stdio (windows-latest)` (1) | failed | El reemplazo dejó de fallar con `Access is denied`, pero durante `TestJobWindowsCursorStorePersistsAtomicCursorAndScopes` línea 55, una lectura recibió `The process cannot access the file because it is being used by another process` (ERROR_SHARING_VIOLATION). Build Windows, focalizados Linux/macOS y lint/vet pasaron; test completo Ubuntu seguía en ejecución al consultar. Se añadió reintento limitado de 100 ms solo para ERROR_SHARING_VIOLATION al abrir el cursor; si persiste, el error se propaga y no se asume cursor cero. Pendiente runner nativo para esta nueva corrección. | https://github.com/yan2005dris-afk/pandorx-harness/actions/runs/49456615619/job/152243124133; https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-replacefilew. |
| Verificación local tras corrección de la aserción de scopes | S2, S4, S5 | sí | Suite focalizada Linux y misma con `-race`; `go vet ./cmd/pandorx`; cross-compile Windows; `gofmt`; `git diff --check` | passed | Suite focalizada Linux 3.079s y race 5.061s; vet, cross-compile, gofmt y diff-check exit 0. Para la suite Unix fue necesario ejecutar fuera del sandbox, que bloqueaba `setsockopt`. No sustituye el CI nativo Windows. | Sin enlace persistente disponible. |
| CI Windows tras retry de sharing | S2, S5 | sí | GitHub Actions run 49457188733, job 152245048484, `job stdio (windows-latest)` (1) | failed | El retry permitió completar las iteraciones concurrentes de `TestJobWindowsCursorStorePersistsAtomicCursorAndScopes`; la prueba falló luego en línea 81 porque esperaba un solo archivo, aunque el mismo caso guarda dos scopes de Job distintos (`store` y `other`). El directorio debe contener exactamente ambos cursores y ningún temporal. Se actualizó la aserción para comprobar esos dos nombres y se volvió a validar localmente. | https://github.com/yan2005dris-afk/pandorx-harness/actions/runs/49457188733/job/152245048484. |

Los checks de implementación se registrarán por unidad con spec IDs, obligatoriedad, comando/job exacto, estado único (`passed`, `failed`, `not_run` o `inconclusive`), resultado observado y enlace de salida cuando exista. No se ocultarán los checks requeridos pendientes. El tamaño de cada unidad se medirá contra su base real con `pandorx pdd pr-size`; al superar 600 líneas se detiene el trabajo.

Referencias técnicas consultadas:
- [Microsoft: Named Pipe Security and Access Rights](https://learn.microsoft.com/en-us/windows/win32/ipc/named-pipe-security-and-access-rights)
- [Microsoft: CreateNamedPipe y `PIPE_REJECT_REMOTE_CLIENTS`](https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-createnamedpipea)
- [go-winio v0.6.4 `pipe.go`](https://github.com/microsoft/go-winio/blob/v0.6.4/pipe.go)
- [go-winio issue #338: pipe squatting](https://github.com/microsoft/go-winio/issues/338) (abierta; evaluar contra la frontera de confianza aprobada y fallar si afecta el endpoint)

## 9. Revisión y checkpoint
Plan preparado en rama aislada `plan/local-job-ipc-windows-a28-2` desde `origin/develop` `5952a48`. Los PR #136 y #137 están mergeados. El checkout principal conserva sus cambios locales.

Plan aprobado por el usuario el 2026-12-14; modo autorizado: delegación Pandorx con checkpoint de revisión manual. El 2026-12-15, el usuario autorizó expresamente que solo PR #142 supere el máximo de 600 líneas para conservar la corrección y los criterios. `ReplaceFileW` más el reintento acotado superó la lectura concurrente en run 49457188733; ese CI reveló que la aserción final omitía el segundo cursor de scope independiente. Se corrigió la expectativa y pasaron Linux, race, vet y cross-compile; falta verificar el test corregido en CI nativo. PR #142 sigue draft sobre `develop`; no se ejecutó reviewer independiente y #54 permanece abierta.
