# Task: Consolidar comandos raíz de `pandorx` (hooks, sync/apply y comandos internos)

Slug: consolidate-cli-commands
Status: archived
Date: 2026-12-30
Plan: `pdd/archive/consolidate-cli-commands.md`

## Context

`pandorx --help` mostraba comandos internos disparados por hooks (`hook-guard`, `trace`), comandos solapados (`apply` vs `sync`, `install-hooks` aislado) y un comando con un solo subcomando de nicho (`test properties`).

## Specs

S1. Agrupar `install-hooks` bajo `pandorx hooks install` manteniendo `install-hooks` como alias oculto (`deprecatedAlias`).
S2. Agrupar `apply` bajo `pandorx sync apply` manteniendo `apply` como alias oculto (`deprecatedAlias`).
S3. Ocultar (`Hidden: true`) los comandos internos/de nicho `hook-guard`, `trace` y `test` en `pandorx --help` manteniéndolos invocables.
S4. Verificar en `TestConsolidatedCommandGroups`, tests de CLI y `go build ./...`.

## Tasks

- [x] T1 (S1, S2, S3): Actualizar `internal/cli/consolidate.go`.
- [x] T2 (S4): Actualizar `internal/cli/consolidate_test.go` y verificar tests + build.
