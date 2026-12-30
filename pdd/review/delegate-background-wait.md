# Plan: Agregar `--wait` a `pandorx delegate --background` y actualizar instrucciones/skill

Status: review
Fecha: 2026-12-30
Task: `pdd/tasks/delegate-background-wait.md`

## 1. Descripción y alcance

1. Extraer la espera de un job individual de `internal/cli/job_cmd.go` a `waitForJobAtDB` / `waitForSingleJob` para reutilizarla en `pandorx delegate --background --wait`.
2. Añadir `--wait` en `internal/cli/delegate_cmd.go` (requiere `--background`), emitiendo el JSON final de `JobWaitResult` al alcanzar un estado terminal o checkpoint humano.
3. Actualizar `OPERATING_INSTRUCTIONS.md` y `skills/delegate.md` para estandarizar `--background --wait` y evitar que los agentes pregunten al usuario tras encolar.

## 2. Archivos afectados

- `internal/cli/job_cmd.go`
- `internal/cli/delegate_cmd.go`, `internal/cli/delegate_cmd_test.go`
- `internal/capabilities/assets/pandorx/OPERATING_INSTRUCTIONS.md`, `internal/capabilities/assets/skills/delegate.md`
- `pdd/tasks/delegate-background-wait.md`, `pdd/review/delegate-background-wait.md`
