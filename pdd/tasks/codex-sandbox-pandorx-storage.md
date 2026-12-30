# Task: Permitir acceso del sandbox de Codex a `~/.pandorx` (base de memorias)

Slug: codex-sandbox-pandorx-storage
Status: archived
Date: 2026-12-30
Plan: `pdd/archive/codex-sandbox-pandorx-storage.md`

## Context

El sandbox `workspace-write` de Codex solo permite escritura dentro del workspace actual. Como SQLite en modo WAL necesita crear/bloquear `-wal`/`-shm` en `~/.pandorx/`, Codex falla al ejecutar `pandorx memory search/remember` y `pandorx knowledge search/remember`.

## Specs

S1. `internal/provider/codex` pasa `--add-dir <storageRoot>` (desde `storage.DefaultStorageRoot()`, respetando `PANDORX_HOME`) al invocar `codex exec`.
S2. `pandorx sync` / `apply` asegura que `~/.codex/config.toml` incluya el directorio de almacenamiento de Pandorx en `[sandbox_workspace_write].writable_roots` preservando entradas previas y comentarios, con rollback en `undo`.
S3. Tests en `internal/provider/codex`, `internal/runner/skills` y `TestArchitectureImportRules` pasan.

## Tasks

- [x] T1 (S1): Agregar `--add-dir` en `internal/provider/codex/codex.go` y actualizar `codex_test.go`.
- [x] T2 (S2, S3): Agregar `EnsureSandboxWritableRoot` en `codex_toml_mcp_writer.go`, cablearlo en `instructions_publish.go` y añadir tests.
