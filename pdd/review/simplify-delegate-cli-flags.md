# Plan: Simplificar la superficie de flags CLI de `pandorx delegate`

Status: review
Fecha: 2026-12-30
Task: `pdd/tasks/simplify-delegate-cli-flags.md`

## 1. Descripción y alcance

Reducir la complejidad visible de `pandorx delegate` eliminando 5 flags redundantes o sin uso real en el CLI:
- `--require-review-approval` (redundante con `--auto-review`)
- `--accept-task-drift`
- `--require-capability`
- `--priority`
- `--authorize-pr-review`

Fuera de alcance: tocar las estructuras internas de `internal/delegation`, `internal/jobs` o `internal/ipc` (donde Studio e hijos sí usan `IdempotencyKey`, `ExecutionBudget`, etc.).

## 2. Archivos afectados

- `internal/cli/delegate_cmd.go`
- `internal/cli/auto_review_guard.go`
- `internal/cli/delegate_cmd_test.go`
- `pdd/tasks/simplify-delegate-cli-flags.md`, `pdd/review/simplify-delegate-cli-flags.md`
