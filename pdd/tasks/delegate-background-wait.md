# Task: Agregar `--wait` a `pandorx delegate --background` y actualizar instrucciones/skill

Slug: delegate-background-wait
Status: review
Date: 2026-12-30
Plan: `pdd/review/delegate-background-wait.md`

## Context

Cuando un agente ejecuta `pandorx delegate --background`, el comando retorna inmediatamente el `job_id` en estado `queued` y algunos hosts cortan el turno para preguntar al usuario en lugar de esperar automáticamente el resultado.

## Specs

S1. `pandorx delegate --wait` requiere `--background` (error `--wait requires --background` si se omite).
S2. `pandorx delegate --background --wait` encola el job, arranca el worker efímero y espera hasta estado terminal o checkpoint humano (`needs_input` / `awaiting_review_approval`) reutilizando el mismo loop y formato JSON que `pandorx job wait <id> --json`.
S3. `OPERATING_INSTRUCTIONS.md` y `skills/delegate.md` recomiendan `--background --wait` y prohíben detenerse a preguntar al usuario tras encolar `--background` sin `--wait`.

## Tasks

- [x] T1 (S1, S2): Extraer `waitForSingleJob` / `waitForJobAtDB` en `internal/cli/job_cmd.go` y agregar `--wait` en `internal/cli/delegate_cmd.go`.
- [x] T2 (S3): Actualizar `OPERATING_INSTRUCTIONS.md` y `internal/capabilities/assets/skills/delegate.md`.
- [x] T3: Añadir tests unitarios en `internal/cli/delegate_cmd_test.go` y verificar tests + build.
