# Plan: Prefijo de proyecto en worktrees y resolución de worktrees desde subdirectorios

Status: review
Fecha: 2026-12-30
Task: `pdd/tasks/worktree-project-prefix-and-root-resolution.md`

## 1. Descripción y alcance

1. Añadir el prefijo del proyecto original (`storage.ProjectPrefix`) a todos los worktrees de jobs (`internal/worktree/worktree.go`) y de tickets (`storage.TicketWorktreePath`).
2. Hacer que `linkedWorktreeRoot` en `internal/storage/paths.go` suba por directorios padre hasta `.git` para que cualquier comando ejecutado dentro de una subcarpeta de un worktree enlazado comparta la base del repositorio raíz en `~/.pandorx/projects/`.

## 2. Archivos afectados

- `internal/storage/paths.go`, `internal/storage/paths_test.go`
- `internal/worktree/worktree.go`
- `pdd/tasks/worktree-project-prefix-and-root-resolution.md`, `pdd/review/worktree-project-prefix-and-root-resolution.md`
