# Task: Prefijo de proyecto en worktrees y resolución de worktrees desde subdirectorios

Slug: worktree-project-prefix-and-root-resolution
Status: review
Date: 2026-12-30
Plan: `pdd/review/worktree-project-prefix-and-root-resolution.md`

## Context

Los worktrees de jobs (`internal/worktree/worktree.go`) y tickets (`storage.TicketWorktreePath`) no llevaban el nombre del proyecto original como prefijo en el directorio final, y `linkedWorktreeRoot` en `internal/storage/paths.go` solo comprobaba `dir/.git` sin subir por directorios padre, provocando que ejecuciones desde subdirectorios de worktrees crearan bases de proyecto separadas en `~/.pandorx/projects/`.

## Specs

S1. `storage.ProjectPrefix(workspaceDir)` devuelve el slug del proyecto original (resolviendo worktrees enlazados y respetando `.pandorx/config.json` `project_name`).
S2. Todos los worktrees creados por `WorktreeManager.CreateWithOptions` y `storage.TicketWorktreePath` llevan `<projectPrefix>-` como prefijo sin duplicarlo ni truncar el sufijo único del job.
S3. `linkedWorktreeRoot` recorre directorios padre hasta encontrar `.git` (deteniéndose si encuentra un `.git` de repo regular o de submódulo), garantizando que subdirectorios de worktrees compartan la base del proyecto original.

## Tasks

- [x] T1 (S1, S2, S3): Implementar `ProjectPrefix`, prefijo en `TicketWorktreePath` y `worktree.go`, y caminado padre en `linkedWorktreeRoot`.
- [x] T2: Actualizar y añadir tests en `internal/storage`, `internal/worktree` y `internal/cli`.
