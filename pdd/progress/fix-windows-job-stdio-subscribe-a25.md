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
| S1, S4 | sí | passed | <code>go test ./cmd/pandorx -run '^(TestJobStdio&#124;TestJobAnswer&#124;TestEffectiveWorkerDBPathRejectsInvalidWorkspace)' -count=1 -timeout 3m</code> | exit 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 0.675s` | local, sin enlace |
| S4 | sí | passed | `go test ./internal/shared/platform/sqlite -run '^TestOpenReadOnly' -count=1 -timeout 3m` | exit 0; `ok github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite 0.059s` | local, sin enlace |
| S3–S5 | sí | passed | `go vet ./cmd/pandorx ./internal/shared/platform/sqlite` | exit 0; sin salida | local, sin enlace |
| S1–S5 | sí | passed | `gofmt -w cmd/pandorx/job_stdio_test.go`; `gofmt -l cmd/pandorx/job_stdio_test.go` | ambos exit 0; el segundo no produjo salida | local, sin enlace |
| S1–S5 | sí | passed | `git diff --check` | exit 0; sin salida | local, sin enlace |
| S2 | sí | failed | CI `job stdio (windows-latest)`, run `49312026563`, job `151731858836`; comando del job: <code>go test ./cmd/pandorx -run '^(TestJobStdio&#124;TestJobAnswer&#124;TestEffectiveWorkerDBPathRejectsInvalidWorkspace)' -count=1 -timeout 3m</code> | el job ejecutó código previo a la aserción diagnóstica y terminó con fallo: `TestJobStdioProcessStreamsDurableEventsAndDisconnectDoesNotMutateJob` hizo panic `interface conversion: interface {} is nil, not map[string]interface {}` en `job_stdio_test.go:50`. Confirma que faltó `result`, pero no revela respuesta ni stderr y no confirma SQLite. | [run 49312026563, job Windows](https://github.com/yan2005dris-afk/pandorx-harness/actions/runs/49312026563/job/151731858836) |
| S1, S2, S4 | sí | inconclusive | CI job requerido: `job stdio (windows-latest)`; comando <code>go test ./cmd/pandorx -run '^(TestJobStdio&#124;TestJobAnswer&#124;TestEffectiveWorkerDBPathRejectsInvalidWorkspace)' -count=1 -timeout 3m</code> | no existe ejecución sobre el cambio diagnóstico; `ci.yml` no tiene `workflow_dispatch`, solo corre con push a `develop`/`main` o PR hacia esas ramas. No se abrió PR ni se tocó #131 según la instrucción; no hay exit code del cambio actual. | [workflow CI](https://github.com/yan2005dris-afk/pandorx-harness/blob/develop/.github/workflows/ci.yml) |
| S2–S3 | sí | not_run | Revisión de respuesta JSON-RPC y stderr del job Windows actualizado | bloqueado hasta ejecutar el test endurecido en Windows; por tanto `engine.go` y `engine_test.go` no se modificaron. | — |
| S5 | sí | passed | `git diff --numstat origin/develop && awk 'END {print NR}' pdd/progress/fix-windows-job-stdio-subscribe-a25.md` | exit 0; 5 líneas de cambio de código y 68 registros de progreso = 73 líneas, inferior al límite de 600. | local, sin enlace |

## 9. Procedencia y memoria

- `pandorx task show 'fix-windows-job-stdio-subscribe-a25' --workspace '/tmp/pandorx-a25-windows-stdio-plan' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-a25-windows-stdio-plan-be6ffb24/pandorx.db' --json`: exit 0; confirmó `Status: progress` y el plan aprobado.
- `pandorx memory search 'A25 STDIO Windows workflow job test DB path JSON-RPC' --workspace '/tmp/pandorx-a25-windows-stdio-plan' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-a25-windows-stdio-plan-be6ffb24/pandorx.db' --source memory`: exit 0; no se encontraron coincidencias.
- `HEAD`, `origin/develop` y merge-base coinciden en `ef2080e6ee5358469ae071932b5c5bf78926b737`; rama `fix/fix-windows-job-stdio-subscribe-a25`.
- Se consultaron logs de CI existentes sin modificar #131. El usuario autorizó abrir un PR borrador diagnóstico para que Windows CI ejecute la aserción nueva y revele la respuesta JSON-RPC y stderr. El PR permanecerá en borrador durante diagnóstico y corrección.