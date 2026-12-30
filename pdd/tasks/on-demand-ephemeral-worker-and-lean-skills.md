# Task: Worker efímero bajo demanda en `pandorx delegate`, instrucciones compactas y skills con recursos

Slug: on-demand-ephemeral-worker-and-lean-skills
Status: archived
Date: 2026-12-30
Plan: `pdd/archive/on-demand-ephemeral-worker-and-lean-skills.md`

## Context

Hoy `pandorx delegate --background` solo activa el autostart del worker (`WorkerSpawnerExec`) cuando `role == "orchestrator"` sin `--ticket`. Para cualquier otro rol (`implementer`, `reviewer`, `planner`) o con `--ticket`, el job queda en `queued, waiting for runner` y exige levantar `pandorx worker` manualmente. Además, cuando sí se auto-arranca, `ResolveWorkerConcurrency` abre el techo completo (default 5) en lugar de abrir 1 slot efímero bajo demanda por delegación.

En paralelo, `OPERATING_INSTRUCTIONS.md` inyecta ~140 líneas en todos los turnos globales de cada agente, y el flujo de importación/sincronización de skills (`ImportSkill`, `SkillFetcherGit`, `publish.go`) solo copia `SKILL.md`, descartando subcarpetas estándar del formato Agent Skills (`scripts/`, `references/`, `assets/`).

## Specs

S1. **Autostart unificado en `pandorx delegate --background`**: toda delegación en segundo plano (cualquier rol, con o sin `--ticket`) adjunta `WorkerSpawnerExec` por defecto, respetando `PANDORX_NO_AUTOSTART=1`.
S2. **Concurrencia efímera 1:1 acotada por techo compartido**: el spawner lanza `pandorx worker --once --concurrency 1` por delegación mientras `activeRunnersCount < techo` (respetando `PANDORX_WORKER_CONCURRENCY`, `SchedulingPolicy.GlobalLimit`, límites por provider/modelo y admission gate de memoria). Al drenar, el proceso termina solo sin dejar daemons en reposo.
S3. **Compatibilidad del comando `pandorx worker`**: `pandorx worker` sigue funcionando para operación manual/continua y tests existentes, pero la documentación y ayuda de CLI presentan `pandorx delegate` como único comando necesario del flujo normal.
S4. **Instruction Budget en `OPERATING_INSTRUCTIONS.md`**: el bloque global inyectado se reduce a ~50–65 líneas (reglas de oro + flujo unificado sin worker manual); los procedimientos detallados pasan a las skills on-demand (`pandorx/SKILL.md` y `skills/delegate.md`) sin pérdida de reglas.
S5. **Skills con recursos hermanos (`scripts/`, `references/`, `assets/`)**: `ImportSkill` (local y GitHub) y `pandorx sync` copian y preservan las subcarpetas estándar junto a `SKILL.md`, con validación estricta de rutas relativas, tamaño máximo y rechazo de symlinks fuera del directorio.
S6. **Monorepos (`AGENTS.md` anidados)**: `projectContextSection` mantiene la referencia al `AGENTS.md` raíz y referencia `AGENTS.md` de subdirectorio cuando la tarea/ticket opera dentro de uno, sin inyectar el contenido completo en el prompt.

## Out of scope

- Eliminar el subcomando `pandorx worker` (sigue siendo el entrypoint interno del proceso desacoplado y modo daemon opcional).
- Cambiar el modelo de leases, heartbeats o recuperación de `internal/jobs` (invariante A32.1).
- Auditoría automática de costo de MCPs de terceros (queda como mejora futura separada).

## Tasks

- [x] T1 (S1, S2, S3): Unificar autostart efímero `--once --concurrency 1` en `delegate_cmd.go`, `worker_spawner.go`, `worker_concurrency.go` y `delegate_service.go`, con tests.
- [x] T2 (S4): Compactar `OPERATING_INSTRUCTIONS.md` y consolidar procedimientos detallados en las skills on-demand, actualizando tests de assets/publicación.
- [x] T3 (S5, S6): Soportar `scripts/`, `references/` y `assets/` en `import_skill.go`, `skill_fetcher.go` y `publish.go`, y `AGENTS.md` anidados en `delegate_service.go`, con tests.

## Log

- L1 (2026-12-30): Spec y plan PDD creados a petición del usuario tras auditar el flujo de worker bajo demanda y las buenas prácticas de Agent Skills / Instruction Budget.
- L2 (2026-12-30): Implementación delegada vía `pandorx delegate` (`lineage=4cc1de114c7a046d`, `junie-lite`). El proceso reportó fallo al cierre tras completar los 3 bloques; se revirtió un renombrado accidental en `internal/arch_guard_test.go` y se verificaron todos los tests (`internal/cli` delegate/worker, `internal/delegation`, `internal/capabilities`, `internal/runner/skills`, `TestArchitectureImportRules` y `go build ./...`). Movido a `pdd/review/`.
