# Task: [ARCH] Refactor incremental de estructura de carpetas en `internal/` y `cmd/pandorx/`

Slug: internal-layout-refactor
Status: active
Date: 2026-12-20
Issue: [#285](https://github.com/yan2005dris-afk/pandorx-harness/issues/285)
Plan: `pdd/plan/internal-layout-refactor.md`
Base branch: `refactor/internal-layout` (desde `develop` @ `edfd78f`)
Worktree: `~/.pandorx/worktrees/refactor-internal-layout`

## Context

Evolucionar de forma incremental la estructura actual de `internal/` (113 paquetes en 9 contextos con subcapas obligatorias `domain/` + `app/` + `adapters/` y 614 imports con alias) y adelgazar `cmd/pandorx/` (86 archivos, ~16.4k LOC) hacia un layout idiomático en Go por paquete de dominio/capacidad con hexagonal selectiva (`provider/`), sin romper comportamiento ni bloquear el trabajo paralelo en `develop`.

## Specs

S1. `internal/` converge a paquetes de primer nivel por capacidad/dominio con nombre propio (`cli`, `tui`, `ipc`, `sqlite`, `state`, `workspace`, `agents`, `config`, `memory`, `pdd`, `jobs`, `chat`, `runner`, `provider`), eliminando la repetición de nombres genéricos (`domain/`, `adapters/`).
S2. Los contextos pequeños (`workspace`, `agents`, `state`, `chat`) colapsan a paquetes planos sin subcarpetas innecesarias; se conserva Ports & Adapters únicamente donde existe polimorfismo real o frontera externa costosa (`provider/`, `Prompter`, `CommunityProvider`, etc.).
S3. Cero fugas arquitectónicas nuevas y resolución de las existentes (`app -> adapters`, `shared/platform/pbt -> orchestration/domain`), verificadas por un test automático de guardias de imports.
S4. `cmd/pandorx/main.go` queda reducido a *composition root* (<100 líneas); la lógica CLI vive en `internal/cli/` y el protocolo/broker IPC vive en `internal/ipc/`.
S5. Cero regresiones funcionales: cada Work Unit deja `go test ./...` y `go vet ./...` en verde (incluyendo chequeo multi-OS para archivos `*_unix.go` / `*_windows.go` / `*_darwin.go`).
S6. Compatibilidad con `studio/` y trabajo paralelo en `develop`: cada WU es autocontenido, revisable y rebasable sobre `refactor/internal-layout`.
S7. ADR 0050 documenta la nueva estructura (enmendando ADR 0027) y las reglas de arquitectura vigentes.
S8. Cero artefactos ni worktrees en `/tmp`; todo el flujo de worktrees vive en `~/.pandorx/worktrees/`.

## Out of scope

- Reescribir reglas de negocio, cambiar esquemas SQLite o alterar contratos CLI/JSON/IPC existentes.
- Cambiar `studio/frontend` o migrar `studio/` fuera de Wails.
- Implementar el seed de conocimiento de estructura por lenguaje (cubierto aparte en [#286](https://github.com/yan2005dris-afk/pandorx-harness/issues/286)).

## Tasks

- [x] T0 (WU0): ADR 0050 + test guardia de imports/arquitectura + resolver las 3 fugas `app -> adapters` y `shared/platform/pbt`.
- [x] T1 (WU1 — Ola 1): colapsar `internal/workspace` (3 paquetes → 1 paquete plano).
- [x] T2 (WU2 — Ola 1): colapsar `internal/agents` (6 paquetes → 1 paquete plano).
- [x] T3 (WU3 — Ola 1): extraer `internal/state` desde `internal/shared/domain`.
- [x] T4 (WU4 — Ola 1): consolidar `internal/sqlite` desde `internal/shared/platform/sqlite`.
- [ ] T5 (WU5 — Ola 2): consolidar `internal/ipc` (cliente, cursor, protocolo y broker Unix/Windows desde `cmd/pandorx/` e `internal/project/adapters/ipc`).
- [ ] T6 (WU6 — Ola 2): migrar `internal/governance` → `internal/config`.
- [ ] T7 (WU7 — Ola 2): colapsar `internal/pdd` a paquete cohesivo.
- [ ] T8 (WU8 — Ola 2): colapsar `internal/chat` absorbiendo `internal/context_mgmt`.
- [ ] T9 (WU9 — Ola 3): consolidar `internal/memory` (memoria de proyecto, knowledge, search FTS5/BM25, recall, doccache, community/context7).
- [ ] T10 (WU10 — Ola 3): consolidar `internal/jobs` (delegate_jobs, workerpool, intentos, recovery, eventos, scheduling).
- [ ] T11 (WU11 — Ola 3): extraer `internal/provider` (`Provider`, `CapabilityReporter`, `Materializer`, `cliexec/` y subpaquetes por proveedor).
- [ ] T12 (WU12 — Ola 3): consolidar `internal/runner` (`run_flow`, `lineage`, `receipts`, `gates`, `verifier`, `apply_skills`, `report`, `profiles`).
- [ ] T13 (WU13 — Ola 4): mover TUI a `internal/tui`.
- [ ] T14 (WU14 — Ola 4): mover comandos Cobra a `internal/cli` y reducir `cmd/pandorx/main.go` (<100 líneas) + limpieza final de carpetas vacías y actualización de docs.

## Log

- L1 (2026-12-20): Rama base `refactor/internal-layout` creada en worktree `~/.pandorx/worktrees/refactor-internal-layout` desde `develop` (`edfd78f`); spec y plan inicial redactados para aprobación.
- L2 (2026-12-20): WU0 completado (S3, S7). Se redactó `docs/decisions/0050-flat-feature-internal-layout.md` (layout por capacidad/dominio, hexagonal selectiva solo donde hay polimorfismo real, reglas de import verificadas); se añadió `internal/arch_guard_test.go` (lee el grafo con `go list`, comprueba `domain` solo importa `domain`, `app` no importa `adapters`, `shared` solo importa `shared` y que negocio no importa `cli`/`tui`, con línea base explícita de 2 fugas preexistentes en `pdd` que se resolverán en WU7). Fugas corregidas sin cambiar comportamiento: los helpers TOML de MCP y el escritor de comandos se movieron a `apply_skills` (su único consumidor); `project/app/status` declara su propio `WorkItemRef` y `cmd/pandorx` convierte desde el adaptador de artefactos; `shared/platform/pbt` pasó a `internal/testutil/pbt`. Verificación: `go vet ./...` → 0; `env -u PANDORX_DELEGATED_ROLE go test ./...` → 0 (105 paquetes ok, 11 sin tests); con el entorno del worker (`PANDORX_DELEGATED_ROLE=implementer`) fallan `cmd/pandorx` y `internal/orchestration/app/delegate` por el guard de rol delegado, artefacto del entorno y no del cambio; `GOOS=windows`/`GOOS=darwin go vet` de los paquetes tocados → 0.
- L3 (2026-12-20): WU1 completado (S1, S2). `internal/workspace/{domain,app,adapters/fs}` colapsado en el paquete plano `workspace` (`workspace.go`, `initialize.go`, `initialize_test.go`) y eliminadas las subcarpetas vacías. Aplicada la regla D2 de ADR 0050: se eliminaron la interfaz `Initializer` y `InitializerFS` (una sola implementación) y `Service` crea `.pandorx/` directamente con un helper privado `initialize`; los tests pasan a ejercitar el FS real con `t.TempDir()` (creación idempotente, modo 0700, directorio vacío y ruta que es fichero). Único llamador externo `cmd/pandorx/init_cmd.go` importa ahora `internal/workspace` sin alias. Verificación: `go vet ./...` → 0; `env -u PANDORX_DELEGATED_ROLE go test ./...` → 0; `go test ./internal/workspace ./cmd/pandorx -run 'TestInit|TestRun'` → 0. Con `PANDORX_DELEGATED_ROLE=implementer` persisten los fallos de entorno ya documentados en L2 (`cmd/pandorx`, `internal/orchestration/app/delegate`), ajenos a este cambio.
- L4 (2026-12-20): WU2 completado (S1, S2, S3). `internal/agents/{domain,app/detect_agents,app/list_agents,adapters/fs,adapters/host}` colapsado en el paquete plano `agents` (`agents.go`, `commands.go`, `manifest.go`, `registry.go`, `detect.go`, `list.go`, `manifest_store.go`, `environment_host.go` y sus tests). Colisiones resueltas como `DetectService`/`NewDetectService` y `ListService`/`NewListService`; se conservan los puertos `Environment` y `ManifestReader` (aíslan OS/subprocesos en tests) y se retiró el puerto sin uso `RegistryProvider` (D2). El comando Cobra se movió a `internal/cli/agent.go` con sus tests; se eliminó el wrapper `commands.go` (solo re-exportaba) y su test duplicado; `internal/agents` ya no importa `spf13/cobra`. Todos los imports de `cmd/pandorx/` e `internal/` apuntan a `internal/agents` sin alias y `cmd/pandorx/main.go` importa `internal/cli`; borradas las carpetas vacías `domain/`, `app/` y `adapters/`. Verificación: `go vet ./...` → 0; `env -u PANDORX_DELEGATED_ROLE go test ./...` → 0 (100 paquetes ok, 10 sin tests; `cmd/pandorx` 568.7s); `go test ./internal -run TestArchitectureImportRules` → 0; `go list -deps ./internal/agents` no incluye `spf13/cobra`.
- L5 (2026-12-20): WU3 completado (S1, S2, S3). `internal/shared/domain/` (14 archivos) movido con `git mv` a `internal/state/` y renombrado a `package state`; el paquete queda hoja puro (0 imports a otros paquetes internos, solo stdlib) y se eliminó el directorio vacío `internal/shared/domain/`. Actualizados los 113 imports de `cmd/pandorx/` e `internal/` eliminando el alias `sdomain`: las colisiones con variables locales `state` se resolvieron renombrando la variable de forma idiomática (`workLogStatus(ls state.State)`, `mapLineageState(ls state.State)`, `jobState` en `job_cmd.go`, `terminal` en `correction_budget_unit_probe_test.go` y `next` en `initial_design.go`). Referencias de ruta migradas a `internal/state/`: `review_strategy.go` y su test (detección de rutas sensibles a arquitectura), `scope_gate_test.go`, `pdd_plan_validator_test.go` (el token `state.go` sigue marcando el archivo como de alto riesgo) y el comentario de `project/domain/delegate_job.go`. `internal/arch_guard_test.go`: nueva regla `state is a leaf package` y excepción explícita para que `domain/` y `shared/` puedan importar `internal/state`. Verificación: `go vet ./...` → 0; `env -u PANDORX_DELEGATED_ROLE go test ./...` → 0 (100 paquetes ok, 10 sin tests; `cmd/pandorx` 128.1s); `go test ./internal -run TestArchitectureImportRules` → 0; `go list -f '{{join .Imports " "}}' ./internal/state` sin paquetes internos; `gofmt -l cmd internal` → vacío.
- L6 (2026-12-20): WU4 completado (S1, S2, S3). `internal/shared/platform/sqlite/` (23 archivos) movido con `git mv` a `internal/sqlite/` conservando `package sqlite` y los tests externos en `package sqlite_test` (sin cambios de esquema, migraciones ni comportamiento: engine, schema y migradores quedan byte a byte igual, solo cambia la ruta). Actualizados los 163 imports de `cmd/pandorx/` e `internal/` y eliminados los alias `platsqlite`/`platformsqlite`; el único choque de nombre real era `cmd/pandorx/job_subscription_observability_test.go`, donde `modernc.org/sqlite` pasa a alias `moderncsqlite` y `internal/sqlite` queda como `sqlite`. `internal/arch_guard_test.go`: nueva regla `sqlite is a leaf package` (0 imports internos, ni de negocio ni de superficies). Corregida la ruta relativa del fixture A34 en `task_revision_migration_test.go` (`../../../../docs` → `../../docs`) por el nuevo nivel de profundidad; los docs históricos con la ruta literal se actualizarán en WU14. Verificación: `go vet ./...` → 0; `env -u PANDORX_DELEGATED_ROLE go test ./...` → 0 (100 paquetes ok, 10 sin tests); `GOOS=windows go vet ./internal/sqlite` → 0; `GOOS=darwin go vet ./internal/sqlite` → 0; `go test ./internal -run TestArchitectureImportRules` → 0; `gofmt -l cmd internal` → vacío.
