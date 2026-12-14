# Plan: Fix Windows CI for Job STDIO subscription (A25 follow-up)

Status: progress

## 1. Descripción y alcance

Corregir el fallo del test de suscripción STDIO en Windows que ya ocurre en `develop`, fuera del alcance de A28.1a.1 y del PR #131.

Tamaño estimado: S–M, condicionado a confirmar el origen; un solo PR desde `develop`, máximo 600 líneas.

## 2. Dependencias previas

- A25 (#51) está integrado y cerrado.
- El fallo se reprodujo en el CI de `develop` (`ef2080e6ee5358469ae071932b5c5bf78926b737`) y en el PR #131.
- El plan está en estado `progress` en el tablero SQLite.

## 3. Specs numeradas

- **S1 — Diagnóstico visible:** En `cmd/pandorx/job_stdio_test.go`, comprobar el tipo de `accepted["result"]` sin panic. Ante respuesta inesperada, imprimir el JSON-RPC completo y `process.stderr`; conservar las aserciones de aceptación.
- **S2 — Confirmar causa Windows:** Repetir el job Windows. Contrastar el error y stderr con el camino de `effectiveWorkerDBPath` y `sqlite.OpenReadOnly`. Hipótesis a comprobar: `internal/shared/platform/sqlite/engine.go` genera con `url.URL` una URI `file://D:/...`, que interpreta `D:` como autoridad.
- **S3 — Corregir y cubrir:** Si S2 confirma la hipótesis, construir una URI de archivo válida para rutas absolutas Windows y añadir regresión a `internal/shared/platform/sqlite/engine_test.go`. Mantener `mode=ro`, `query_only` y el resto de semántica. Si la causa no corresponde a estos paths, detener implementación y pedir aprobación de una revisión del alcance.
- **S4 — Regresión de STDIO:** Reejecutar en Windows `go test ./cmd/pandorx -run '^(TestJobStdio|TestJobAnswer|TestEffectiveWorkerDBPathRejectsInvalidWorkspace)' -count=1 -timeout 3m`; ejecutar además los tests focalizados en Linux y el test `OpenReadOnly` de SQLite.
- **S5 — Evidencia y límites:** Registrar resultados reales, formato, vet, diff-check y tamaño contra `origin/develop`. No cerrar #51 ni modificar el PR #131. Abrir un PR en borrador para ejecutar Windows CI con el diagnóstico; mantenerlo en borrador hasta identificar la causa, corregirla dentro del alcance aprobado y dejar los checks en verde.

## 4. Contrato de entrada

El CLI `pandorx job stdio`, la semántica de suscripción A24/A25, `PANDORX_DB`, SQLite read-only y el fixture sintético existente en `job_stdio_test.go`.

## 5. Contrato de salida

Una suscripción local válida puede leer el Job preparado desde una ruta absoluta en Windows; si la petición falla, el test muestra el error real sin panic. El protocolo JSON-RPC y su privacidad no cambian.

## 6. Seguridad y resiliencia

Usar solo DB y Jobs sintéticos bajo `t.TempDir`. No registrar el contenido de tareas reales ni exponer preguntas/outputs en el protocolo. No aceptar rutas SQLite alternativas no verificadas ni cambiar permisos de DB.
- **Destructive Testing Plan:** DB temporal creada por el test y eliminada al finalizar.

## 7. Archivos afectados

- `cmd/pandorx/job_stdio_test.go`
- `internal/shared/platform/sqlite/engine.go`
- `internal/shared/platform/sqlite/engine_test.go`
- `pdd/progress/fix-windows-job-stdio-subscribe-a25.md`

Si el diagnóstico apunta a otra ruta, parar y revisar este plan antes de editarla.

## 8. Informe de verificación

Estados posibles por check: `passed`, `failed`, `not_run`, `inconclusive`.

| Specs | Requerido | Estado | Comando o CI job | Resultado y salida observada | Enlace |
|---|---|---|---|---|---|
| S1–S2 | sí | failed | CI `job stdio (windows-latest)`, run `49318825186`, job `151756107802`; `go test ./cmd/pandorx -run '^(TestJobStdio&#124;TestJobAnswer&#124;TestEffectiveWorkerDBPathRejectsInvalidWorkspace)' -count=1 -timeout 3m` | Exit 1 en el commit pre-fix `78391609504a515e15f42ea030386daef62c6b21`. Salida observada: JSON-RPC `{"error":{"code":-32000,"data":{"error":{"code":"internal_error"},"protocol":"pandorx.job-subscription","request_id":"sub-1","type":"error","version":1},"message":"job unavailable"},"id":"sub-1","jsonrpc":"2.0"}`; stderr: `sqlite: connect read-only C:\Users\RUNNER~1\AppData\Local\Temp\pandorx-test-home-1168836746\projects\001-0c24e1c1\pandorx.db: SQL logic error: invalid uri authority: C: (1)`. La misma ejecución mostró el panic de `TestJobStdioPinsDatabaseOverrideForSession` en `job_stdio_test.go:149`. | [run 49318825186, job Windows](https://github.com/yan2005dris-afk/pandorx-harness/actions/runs/49318825186/job/151756107802) |
| S1, S4 | sí | passed | `go test ./cmd/pandorx -run '^(TestJobStdio&#124;TestJobAnswer&#124;TestEffectiveWorkerDBPathRejectsInvalidWorkspace)' -count=1 -timeout 3m` | Exit 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 0.648s`. | local, sin enlace |
| S3–S4 | sí | passed | `go test ./internal/shared/platform/sqlite -run '^TestOpenReadOnly' -count=1 -timeout 3m` | Exit 0; `ok github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite 0.075s`. El test `TestOpenReadOnlyWindowsDrivePath` está incluido pero se omite en Linux por requerir una ruta drive-letter de Windows. | local, sin enlace |
| S3–S5 | sí | passed | `go vet ./cmd/pandorx ./internal/shared/platform/sqlite` | Exit 0; sin salida. | local, sin enlace |
| S1–S5 | sí | passed | `gofmt -w internal/shared/platform/sqlite/engine.go internal/shared/platform/sqlite/engine_test.go cmd/pandorx/job_stdio_test.go`; `gofmt -l internal/shared/platform/sqlite/engine.go internal/shared/platform/sqlite/engine_test.go cmd/pandorx/job_stdio_test.go` | Ambos exit 0; `gofmt -l` no produjo salida. | local, sin enlace |
| S1–S5 | sí | passed | `git diff --check` | Exit 0; sin salida. | local, sin enlace |
| S2–S4 | sí | passed | CI `job stdio (windows-latest)`, run `49320947951`, job `151763744961`; `go test ./cmd/pandorx -run '^(TestJobStdio&#124;TestJobAnswer&#124;TestEffectiveWorkerDBPathRejectsInvalidWorkspace)' -count=1 -timeout 3m` | Exit 0 en Windows Server 2025 después de la corrección. El test end-to-end de STDIO ejercita la apertura read-only con ruta de drive Windows. `TestOpenReadOnlyWindowsDrivePath` se omite en Linux; la regresión directa también queda disponible para correr en Windows. | [run 49320947951, job Windows post-fix](https://github.com/yan2005dris-afk/pandorx-harness/actions/runs/49320947951/job/151763744961) |
| S5 | sí | passed | `git diff --numstat origin/develop` | Exit 0; 130 líneas añadidas + 5 eliminadas = 135 líneas de cambio, bajo el límite de 600. Numstat: `job_stdio_test.go` 23/4, `engine.go` 5/1, `engine_test.go` 35/0, este informe 67/0. | local, sin enlace |

## 9. Procedencia y memoria

- `pandorx task show 'fix-windows-job-stdio-subscribe-a25' --workspace '/tmp/pandorx-a25-windows-stdio-plan' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-a25-windows-stdio-plan-be6ffb24/pandorx.db' --json`: exit 0; el campo `plan_markdown` confirma el alcance aprobado y estado `progress`.
- `pandorx memory search 'Windows SQLite read-only URI; job STDIO subscribe assertions; A25 follow-up conventions' --workspace '/tmp/pandorx-a25-windows-stdio-plan' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-a25-windows-stdio-plan-be6ffb24/pandorx.db' --source memory`: exit 0; no se encontraron coincidencias.
- El run 49318825186 corresponde a `78391609504a515e15f42ea030386daef62c6b21` y su log Windows confirma el URI malformado y el panic secundario; no se modificó #51 ni PR #131.
- PR #132 permanece en borrador como checkpoint de revisión humana; el run post-fix `49320947951` concluyó en verde, incluido `job stdio (windows-latest)` (job `151763744961`) y el control de tamaño. No se modificó #51 ni PR #131.