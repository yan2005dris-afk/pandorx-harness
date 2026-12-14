# Plan: A28.1b — Cliente IPC Unix y cursor durable

Status: progress

## 1. Descripción y alcance
A28.1b entrega un store durable de cursor y un cliente consumidor del broker Unix A28.1a.2, confirmando el evento solo después de que el consumidor lo acepte.

La entrega aprobada son dos commits ordenados en esta rama, sin abrir ni publicar PRs: PR1 apunta a `develop` y contiene solo el store, sus pruebas y la primera evidencia PDD; PR2 se apila sobre PR1 y contiene el cliente Unix, sus pruebas de integración, la documentación y la actualización de la misma evidencia PDD. Las rutas exactas siguientes coinciden con las registradas en el ticket SQLite. A28.2 (named pipes Windows) queda fuera de alcance.

Cada commit se mide por separado con `pandorx pdd pr-size` contra su base real: objetivo ≤400 líneas y máximo absoluto 600. Si cualquiera no cabe, detenerse y presentar los datos y propuesta; no reducir aceptación ni ampliar alcance.

## 2. Dependencias previas
- A28.1a.2 (#133 y #134) debe estar en `origin/develop`; SHA de base comprobado antes de editar: `fc1eb73474adceee2ee1c77952cc81d281917681` (`test(job): harden Unix broker integration (#134)`).
- A24, A25 y A27; consumir el broker/socket y el contrato A25 existentes.

## 3. Specs numeradas
- **S1 — Cliente A25 Unix**: Añadir cliente Linux/macOS dentro de `cmd/pandorx`, reutilizando los tipos, framing, dispatcher y contrato/versionado A25; no duplicar JSON-RPC/NDJSON ni el dispatcher. Entregar eventos de un Job en orden y validar protocolo, Job y cursor. Filtros pueden producir gaps; preservar el cursor global exclusivo y aceptar solo cursores crecientes.
- **S2 — Cursor durable y reconexión**: Guardar solo el cursor numérico, de forma atómica, bajo un directorio `job-cursors` adyacente a la DB efectiva (convención DB-adjacent existente para `backups`), delimitado por workspace canónico, DB, Job y filtro/protocolo. Directorio privado (0700), archivo privado (0600), sincronización y rename atómico; tratar corrupción, symlinks, permisos y errores de persistencia explícitamente, nunca reiniciar a cero salvo ausencia del archivo. Persistir exclusivamente después de que el consumidor acepte el evento; un fallo entre entrega y persistencia permite redelivery (at-least-once), nunca pérdida por avance prematuro. Reconectar y reiniciar desde el último cursor confirmado.
- **S3 — Resiliencia y compatibilidad**: Probar orden, exclusividad, redelivery en fallo parcial, reinicio completo, aislamiento entre Jobs/filtros/workspaces/DBs, cursor corrupto, permisos, cancelación, consumidor lento, cierre no mutante y compatibilidad A25. Usar solo DB/Jobs sintéticos, sockets temporales y cursores bajo `t.TempDir`. Ejecutar verificaciones Linux locales y dejar cobertura nativa Linux/macOS a CI; no afirmar ejecución nativa macOS desde este host Linux.

## 4. Contrato de entrada
- Broker/socket Unix A28.1a.2 y el enlace A25 STDIO ya implementado. El broker delega a `serveJobStdioWithDB`; el cliente solo consume `jobs/subscribe` y notificaciones `jobs/event`.
- Eventos A25 tienen cursores globales exclusivos. En una suscripción filtrada, gaps son válidos; solo el cursor del evento entregado puede confirmarse.
- Al cancelar o cerrar, terminar únicamente la sesión del cliente; no contestar, pausar, cancelar ni mutar Jobs.

## 5. Contrato de salida
- Cliente Unix y store de cursor reusable dentro del límite del paquete/API existente de A28.1a; cursor reanudable durable y acotado por identidad completa de la suscripción.
- Sin cambios A25, dispatcher, schema/migraciones SQLite, named pipes Windows, UI de Studio ni daemon automático.
- Actualizar `docs/architecture/job-subscription-local-ipc-v1.md` y esta evidencia PDD. No cerrar #54, no abrir PR ni ejecutar reviewer automático; dejar la tarea esperando aprobación humana.

## 6. Seguridad y resiliencia
- Rechazar cursor corrupto/no numérico/negativo, rutas que no sean archivos/directorios regulares propios, enlaces simbólicos, permisos inseguros y cualquier fallo de lectura/escritura/sync. No ocultar fallos ni convertir estado inaccesible en cursor cero.
- No almacenar payloads de eventos. Cursor almacenado únicamente después de la entrega satisfactoria al callback del consumidor. Errores de callback/persistencia paran la sesión sin avanzar cursor.
- I/O síncrono y con backpressure acotado; la cancelación cierra el socket local, no opera sobre el Job.
- **Destructive Testing Plan:** solo DB/Jobs sintéticos, sockets temporales y cursores bajo `t.TempDir`; no acceder ni mutar datos reales.

## 7. Archivos afectados
- **PR1 → `develop`**: `cmd/pandorx/job_cursor_store.go`, `cmd/pandorx/job_cursor_store_test.go`, `pdd/progress/local-job-ipc-unix-client-a28-1b.md` (primera evidencia PDD).
- **PR2 → apilado sobre PR1**: `cmd/pandorx/job_unix_client.go`, `cmd/pandorx/job_unix_client_test.go`, `docs/architecture/job-subscription-local-ipc-v1.md`, `pdd/progress/local-job-ipc-unix-client-a28-1b.md` (actualización de la misma evidencia PDD).
- No añadir ni modificar rutas fuera de las registradas para estos dos PRs.

## 8. Verificación y evidencia
Cada fila registra una sola verificación, sus specs, obligatoriedad, un único estado (`passed`, `failed`, `not_run` o `inconclusive`), comando/CI exacto, código o resultado reportado, salida observada y enlace cuando exista. Los registros de PR1 se conservan en su commit; PR2 añade resultados y tamaños a esta misma sección.

| Specs | Requerido | Estado | Comando o CI job exacto | Código / resultado y salida observada | Enlace |
|---|---|---|---|---|---|
| S1–S3 | Sí | passed | `pandorx task show 'local-job-ipc-unix-client-a28-1b' --workspace '/home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-harness/pandorx.db' --json` | Exit 0; ticket `status=progress`; `plan_markdown` confirma los requisitos y rutas de ambos PRs. | No disponible; salida local |
| S1–S3 | Sí | passed | `git status --short --branch && git branch --show-current && git log -5 --oneline --decorate && git diff --stat && git diff --cached --stat` | Exit 0; rama `feat/local-job-ipc-unix-client-a28-1b`; `HEAD` y `origin/develop` son `fc1eb73474adceee2ee1c77952cc81d281917681` (#134). El worktree contiene borradores sin seguimiento `job_cursor_store.go`, `job_unix_client.go`, `job_unix_client_test.go` y este PDD; no hay cambios staged. La nota anterior que decía “worktree limpio” era inexacta y queda reemplazada. | No disponible; salida local |
| S1–S2 | Sí | passed | `pandorx memory search 'A28 local IPC transport opt-in unix job subscription socket cursor identity account boundary' --workspace '/home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-harness/pandorx.db' --source memory` | Exit 0; 5 coincidencias; las decisiones relevantes identifican identidad por cuenta del SO, transporte local opt-in y journal durable de transiciones. | No disponible; salida local |
| S2 | No (reproducción TDD esperada) | failed | `go test ./cmd/pandorx -run '^TestJobCursorStoreCanonicalizesNonexistentDatabaseThroughSymlink$' -count=1` | Exit 1 antes del fix; symlink DB produjo ruta/hash bajo `alias`, mientras la ruta canónica usó `data`; la misma identidad quedó dividida. | No disponible; salida local |
| S2 | Sí | passed | `go test ./cmd/pandorx -run '^TestJobStdioCursorStoreCanonicalizesNonexistentDatabaseThroughSymlink$' -count=1` | Exit 0 después del fix; prefijo existente más largo resolvió correctamente DB/workspace aunque el archivo DB no exista. | No disponible; salida local |
| S2–S3 | Sí | passed | `go test ./cmd/pandorx -run '^TestJobStdioCursorStore' -count=1` | Exit 0; store: atomicidad con lectores concurrentes, monotonía, numeric-only, modos privados, aislamiento completo, corrupción, permisos y symlinks. | No disponible; salida local |
| S2–S3 | Sí | passed | `go test -race ./cmd/pandorx -run '^TestJobStdioCursorStore' -count=1` | Exit 0; suite del store con detector de carreras habilitado. | No disponible; salida local |
| S2–S3 | Sí | passed | `gofmt -d cmd/pandorx/job_cursor_store.go cmd/pandorx/job_cursor_store_test.go` | Exit 0; salida vacía, ambos archivos formateados. | No disponible; salida local |
| S2–S3 | Sí | passed | `go vet ./cmd/pandorx` | Exit 0; sin diagnósticos. | No disponible; salida local |
| S3 | Sí | not_run | `CI / job stdio (ubuntu-latest)`; `.github/workflows/ci.yml`, step `Run focused STDIO tests` | No ejecutado; los PRs no se abren/publican en esta tarea, por lo que GitHub Actions no se activa. La matriz ya incluye Ubuntu y el filtro incluye `TestJobStdio*`. | — |
| S3 | Sí | not_run | `CI / job stdio (macos-latest)`; `.github/workflows/ci.yml`, step `Run focused STDIO tests` | No ejecutado; los PRs no se abren/publican en esta tarea, por lo que GitHub Actions no se activa. La matriz ya incluye macOS y el filtro incluye `TestJobStdio*`. | — |
| S1–S3 | Sí | passed | `git diff --cached --check` | Exit 0; no se encontraron errores de whitespace en el diff de PR1. | No disponible; salida local |
| S1–S3 | Sí | passed | `pandorx pdd pr-size --base origin/develop --head eee93a3` | Exit 0; PR1 `eee93a3`, merge base `fc1eb73474adceee2ee1c77952cc81d281917681`, `+493/-0`, `493/600`. El límite absoluto se cumple, pero se excede el objetivo recomendado de 400; se conserva la división aprobada sin reducir aceptación. | No disponible; salida local |
| S1–S3 | Sí | passed | `go test ./cmd/pandorx -run '^TestJobStdioUnixClient' -count=1` | Exit 0; cliente Unix: orden/gaps, callback lento, persistencia tras aceptación, cancelación no mutante, reinicio/redelivery, reconexión automática y rechazo de JSON trailing. | No disponible; salida local |
| S1–S3 | Sí | passed | `go test ./cmd/pandorx -run '^(TestJobStdio|TestJobAnswer|TestEffectiveWorkerDBPathRejectsInvalidWorkspace|TestJobUnixBroker|TestJobUnixEndpoint|TestListenJobUnixEndpoint)' -count=1 -timeout 3m` | Exit 0; job CI focalizado A25/broker/socket/cliente en Linux, 9.706s. | No disponible; salida local |
| S1–S3 | Sí | passed | `go test -race ./cmd/pandorx -run '^(TestJobStdio|TestJobAnswer|TestEffectiveWorkerDBPathRejectsInvalidWorkspace|TestJobUnixBroker|TestJobUnixEndpoint|TestListenJobUnixEndpoint)' -count=1 -timeout 3m` | Exit 0; mismo conjunto con detector de carreras, 20.366s. | No disponible; salida local |
| S1–S3 | No (suite ampliada) | failed | `go test ./cmd/pandorx -count=1` | Exit 1, 159.760s; pruebas preexistentes de comandos delegate fallaron porque el runtime del agente rechaza su ejecución directa bajo el rol `implementer` (“delegated role ... cannot run this command”). Los checks focalizados sí pasaron. | No disponible; salida local |
| S1–S3 | Sí | passed | `go vet ./...` | Exit 0; sin diagnósticos. | No disponible; salida local |
| S1–S3 | Sí | passed | `gofmt -d cmd/pandorx/job_cursor_store.go cmd/pandorx/job_cursor_store_test.go cmd/pandorx/job_unix_client.go cmd/pandorx/job_unix_client_test.go` | Exit 0; salida vacía, los cuatro archivos Go están formateados. | No disponible; salida local |
| S1–S3 | Sí | passed | `git diff --cached --check` | Exit 0; diff stageado de PR2, cuatro rutas; no se encontraron errores de whitespace. | No disponible; salida local |
| S1–S3 | Sí | passed | `pandorx task create --slug 'local-job-ipc-unix-client-a28-1b' --title 'A28.1b — Cliente IPC Unix y cursor durable' --status review --workspace '/home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness' --json` | Exit 0; el ticket SQLite `task-local-job-ipc-unix-client-a28-1b` quedó en `review`; el `plan_markdown` aprobado se conservó. | No disponible; salida local |
| S1–S3 | Sí | passed | `pandorx pdd pr-size --base eee93a3 --head HEAD` | Exit 0; PR2 `HEAD` sobre PR1 `eee93a3`: `+521/-2`, `523/600`. Bajo el máximo, pero supera el objetivo recomendado de 400; se conserva el alcance aprobado de dos PRs. | No disponible; salida local |

## 9. Revisión y checkpoint
PR1 y PR2 están en la rama del ticket; el ticket SQLite está en `review`. No abrir ni publicar PRs, no cerrar #54 ni ejecutar reviewer automático; esperar aprobación humana.