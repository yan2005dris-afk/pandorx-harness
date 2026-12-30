# Plan: Permitir acceso del sandbox de Codex a `~/.pandorx` (base de memorias)

Status: review
Fecha: 2026-12-30
Task: `pdd/tasks/codex-sandbox-pandorx-storage.md`

## 1. Descripción y alcance

Resolver el bloqueo del sandbox `workspace-write` de Codex al acceder a las bases SQLite (WAL) en `~/.pandorx/` en ambos escenarios:
1. **Codex invocado por Pandorx (`pandorx delegate`)**: pasar `--add-dir <storageRoot>` en `internal/provider/codex/codex.go`.
2. **Codex como agente host**: escribir/actualizar `[sandbox_workspace_write].writable_roots` en `~/.codex/config.toml` durante `pandorx sync`/`apply` preservando el contenido existente y con soporte de rollback (`undo`).

## 2. Archivos afectados

- `internal/provider/codex/codex.go`, `internal/provider/codex/codex_test.go`
- `internal/runner/skills/codex_toml_mcp_writer.go`, `internal/runner/skills/codex_sandbox_writable_root_test.go`
- `internal/runner/skills/instructions_publish.go`
- `pdd/tasks/codex-sandbox-pandorx-storage.md`, `pdd/review/codex-sandbox-pandorx-storage.md`
