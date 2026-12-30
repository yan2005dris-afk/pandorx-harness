# Plan: Consolidar comandos raíz de `pandorx` (hooks, sync/apply y comandos internos)

Status: review
Fecha: 2026-12-30
Task: `pdd/tasks/consolidate-cli-commands.md`

## 1. Descripción y alcance

Reducir el ruido en `pandorx --help` usando el mismo mecanismo de `internal/cli/consolidate.go` sin romper compatibilidad:
- `pandorx hooks install` (alias oculto: `install-hooks`)
- `pandorx sync apply` (alias oculto: `apply`)
- Ocultar `hook-guard`, `trace` y `test` del menú raíz (`Hidden: true`) manteniéndolos 100% invocables por hooks y tests.

## 2. Archivos afectados

- `internal/cli/consolidate.go`
- `internal/cli/consolidate_test.go`
- `pdd/tasks/consolidate-cli-commands.md`, `pdd/review/consolidate-cli-commands.md`
