# Task: Simplificar la superficie de flags CLI de `pandorx delegate`

Slug: simplify-delegate-cli-flags
Status: archived
Date: 2026-12-30
Plan: `pdd/archive/simplify-delegate-cli-flags.md`

## Context

`pandorx delegate` exponía 26 flags planas, incluyendo una redundancia directa (`--require-review-approval` vs `--auto-review`) y 4 flags de bajo valor o nicho que ningún flujo de Studio/IPC consume desde el CLI (`--accept-task-drift`, `--require-capability`, `--priority`, `--authorize-pr-review`).

## Specs

S1. Eliminar `--require-review-approval` del CLI (el default sigue siendo pausar para aprobación humana; `--auto-review` es el único opt-in explícito).
S2. Eliminar `--accept-task-drift`, `--require-capability`, `--priority` y `--authorize-pr-review` de `pandorx delegate`, manteniendo intacta la lógica interna en `internal/delegation` y `internal/jobs` usada por Studio/IPC/hijos.
S3. Verificar con tests de `internal/cli` y `go build ./...` que las 5 flags ya no están registradas y que el resto de flujos (`--group`, `--idempotency-key`, `--auto-review`, budgets, timeouts) siguen funcionando.

## Tasks

- [x] T1 (S1, S2): Limpiar `internal/cli/delegate_cmd.go` y `internal/cli/auto_review_guard.go`.
- [x] T2 (S3): Actualizar `internal/cli/delegate_cmd_test.go` y verificar tests + build.
