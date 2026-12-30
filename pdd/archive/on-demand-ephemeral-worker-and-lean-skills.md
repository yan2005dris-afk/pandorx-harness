# Plan: Worker efímero bajo demanda en `pandorx delegate`, instrucciones compactas y skills con recursos

Status: review
Fecha: 2026-12-30
Task: `pdd/tasks/on-demand-ephemeral-worker-and-lean-skills.md`

## 1. Descripción y alcance

Este plan unifica la experiencia de delegación en segundo plano en un único comando de usuario (`pandorx delegate`) eliminando la necesidad de mantener un `pandorx worker` corriendo manualmente, y aplica las prácticas de *Instruction Budget* y *Progressive Disclosure* al sistema de instrucciones y skills de Pandorx.

Alcance:
1. **Bloque 1 (S1–S3) — Worker efímero bajo demanda**:
   - Activar `WorkerSpawnerExec` para **todas** las delegaciones `--background` en `pandorx delegate`.
   - Lanzar `pandorx worker --once --concurrency 1` por cada delegación encolada mientras haya capacidad libre bajo el techo compartido (`PANDORX_WORKER_CONCURRENCY` / `SchedulingPolicy.GlobalLimit`), en lugar de abrir siempre 5 slots fijos en un solo proceso.
   - Mantener `pandorx worker` como entrypoint del proceso desacoplado y modo daemon opcional, limpiando la guía operativa para que el flujo estándar no pida abrir otra terminal.
2. **Bloque 2 (S4) — `OPERATING_INSTRUCTIONS.md` compacto**:
   - Reducir `OPERATING_INSTRUCTIONS.md` de ~140 líneas a ~50–65 líneas (solo reglas de oro transversales y flujo unificado `pandorx delegate`).
   - Trasladar procedimientos detallados (PDD scaffold/export, memoria `category_approval_required`, planificación inicial, navegación AST Go) a las skills on-demand (`internal/capabilities/assets/pandorx/SKILL.md` y `internal/capabilities/assets/skills/delegate.md`).
3. **Bloque 3 (S5–S6) — Paquetes completos de Skills + `AGENTS.md` en monorepos**:
   - Soportar `scripts/`, `references/` y `assets/` al importar skills locales o desde GitHub (`ImportSkill` / `SkillFetcherGit`) y preservarlos en `pandorx sync` (`publish.go`), con límites de tamaño y validación de rutas/symlinks.
   - Permitir que `projectContextSection` referencie `AGENTS.md` anidados relevantes en monorepos además del `AGENTS.md` raíz.

Fuera de alcance:
- Cambios en la máquina de estados o recuperación de leases de `internal/jobs` (ADR / A32.1).
- Eliminación física del subcomando `pandorx worker`.
- Cambios en el catálogo de MCPs o alertas de costo de MCPs externos.

Tamaño estimado: M (~350–450 líneas de código + tests).
Estrategia de entrega: Ejecutable en 1 PR consolidado o dividido en 2 PRs (PR1: Bloque 1 + 2; PR2: Bloque 3) si supera el presupuesto de revisión.

## 2. Dependencias previas

Verificado en el código actual:
- `internal/delegation/worker_spawner.go`: ya implementa `WorkerSpawnerExec` lanzando `pandorx worker --once --concurrency <N>` desacoplado (`startDetachedProcess`) y respetando `PANDORX_NO_AUTOSTART=1`.
- `internal/cli/delegate_cmd.go:212-214`: hoy solo asigna `cfg.Runner = delegation.NewWorkerSpawnerExec(...)` si `role == "orchestrator" && ticket == ""`.
- `internal/delegation/worker_concurrency.go:25-30`: `ResolveWorkerConcurrency` con `ScaleToQueue: true` retorna `ceiling` (default 5) en cuanto `Queued >= 1`.
- `internal/delegation/delegate_service.go:424-445`: `runnerAlive` / `runnerAtCapacity` ya consultan leases activos en SQLite (`activeRunnersCount`).
- `internal/capabilities/import_skill.go` y `skill_fetcher.go`: hoy solo leen y escriben `SKILL.md`.
- `internal/runner/skills/publish.go`: publica el cuerpo de `SKILL.md` en `~/.agents/skills/<id>/SKILL.md`.
- `internal/arch_guard_test.go`: valida fronteras entre paquetes de `internal/` (no se introducen dependencias nuevas entre capas).

## 3. Specs numeradas

- **S1 - Autostart universal en `delegate --background`**: `runDelegate` adjunta `WorkerSpawnerExec` siempre que `background == true` (cualquier rol, con o sin `--ticket`), respetando `PANDORX_NO_AUTOSTART=1`.
- **S2 - Un slot efímero por delegación acotado por techo**: `WorkerSpawnerExec` lanza `worker --once --concurrency 1`. En `DelegateService.Execute`, cuando se encola un job y `!runnerAtCapacity(ctx, cfg.Jobs)`, se invoca `EnsureRunner`; si la cola supera el techo (`activeRunnersCount >= ceiling`), no se spawnean procesos extra y los workers activos drenan la cola al liberar su slot (o se aplica native overflow si está configurado).
- **S3 - Compatibilidad y UX unificada**: `pandorx worker` mantiene sus flags (`--once`, `--concurrency`, etc.) para compatibilidad y tests existentes; la ayuda de `delegate` y las instrucciones operativas muestran únicamente `pandorx delegate` para el flujo normal.
- **S4 - Instruction Budget**: `OPERATING_INSTRUCTIONS.md` queda ≤ 65 líneas con las reglas de oro y el flujo sin worker manual; los detalles procedimentales viven en las skills on-demand sin perder ninguna regla.
- **S5 - Recursos de Skills seguros**: `ImportSkill` (local y GitHub) copia `SKILL.md` y archivos regulares dentro de `scripts/`, `references/` y `assets/` con límite acumulado (ej. ≤ 4 MiB, sin symlinks ni path traversal), y `publishCanonical` en `internal/runner/skills/publish.go` los preserva al sincronizar.
- **S6 - `AGENTS.md` anidados**: `projectContextSection` mantiene la referencia a `AGENTS.md` raíz y añade `AGENTS.md` de subdirectorio cuando se indique una ruta/contexto dentro de un subpaquete, sin incrustar el contenido del archivo.

## 4. Contrato de entrada

- Invocación CLI `pandorx delegate --role <rol> --task "..." --background [--ticket <slug>]`.
- Invocación CLI `pandorx capability skill import <local|github:...>` y `pandorx sync`.
- Variables de entorno existentes: `PANDORX_WORKER_CONCURRENCY`, `PANDORX_NO_AUTOSTART`, `PANDORX_WORKER_MIN_FREE_MB`.

## 5. Contrato de salida

- `pandorx delegate --background` devuelve el JSON habitual con `job_id`, `state: "queued"` y `notice: "queued; started a worker (pid ...)"` cuando arranca un slot efímero, sin requerir un daemon previo.
- Al finalizar el/los jobs drenados, el proceso `worker --once --concurrency 1` termina con código 0 (o error de job si falló).
- Skills importadas con `scripts/`, `references/` o `assets/` conservan su estructura bajo `~/.agents/skills/<id>/`.

## 6. Seguridad y resiliencia

- **Límite de procesos en ráfaga**: `EnsureRunner` nunca supera el techo (`activeRunnersCount < WorkerConcurrencyCeiling()`), y cada worker aplica `SchedulingPolicy.GlobalLimit` + admission gate de RAM (`PANDORX_WORKER_MIN_FREE_MB`).
- **Seguridad de rutas en Skills**: rechazo estricto de symlinks, rutas absolutas o `..` al copiar `scripts/`, `references/` y `assets/`; límite de tamaño por archivo (1 MiB) y por paquete de skill (4 MiB).
- **Testing destructivo / aislado**: todos los tests usan `t.TempDir()`, SQLite temporal y `PANDORX_NO_AUTOSTART=1` o spawner falso en unit tests; nunca tocan `~/.pandorx` ni `~/.agents` reales del usuario.

## 7. Archivos afectados

- **Bloque 1 (Worker efímero)**:
  - `internal/cli/delegate_cmd.go`
  - `internal/delegation/worker_spawner.go`
  - `internal/delegation/worker_concurrency.go`
  - `internal/delegation/delegate_service.go`
  - `internal/delegation/worker_spawner_test.go`, `internal/delegation/worker_concurrency_test.go`, tests CLI en `internal/cli/`
- **Bloque 2 (Instrucciones compactas)**:
  - `internal/capabilities/assets/pandorx/OPERATING_INSTRUCTIONS.md`
  - `internal/capabilities/assets/pandorx/SKILL.md`
  - `internal/capabilities/assets/skills/delegate.md`
  - `internal/capabilities/skills_builtin_test.go`, `internal/runner/skills/instructions_publish_test.go`
- **Bloque 3 (Skills con recursos + monorepo)**:
  - `internal/capabilities/import_skill.go`
  - `internal/capabilities/skill_fetcher.go`
  - `internal/runner/skills/publish.go`
  - `internal/delegation/delegate_service.go`
  - `internal/capabilities/import_skill_test.go`, `internal/runner/skills/publish_skills_test.go`

## 8. Plan de verificación

1. `go test ./internal/cli -run 'TestDelegate|TestWorker'` → **PASS** (`4.635s`)
2. `go test -count=1 ./internal/delegation/... ./internal/capabilities/... ./internal/runner/skills/...` → **PASS** (`delegation 2.443s`, `capabilities 0.683s`, `runner/skills 0.628s`)
3. `go test ./internal -run TestArchitectureImportRules` → **PASS** (`0.459s`)
4. `go build ./...` → **PASS** (exit 0)

## 9. Memoria y decisiones a registrar al cierre

- Al cerrar la implementación, registrar en memoria del proyecto (`pandorx memory remember`) la decisión de worker efímero 1:1 bajo demanda (`worker --once --concurrency 1`) y el soporte de recursos hermanos en skills, con referencia al PR/commit.
