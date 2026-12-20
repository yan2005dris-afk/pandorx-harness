# Plan: [ARCH] Refactor incremental de estructura de carpetas en `internal/` y `cmd/pandorx/`

Status: progress
Revision: 1
Fecha: 2026-12-20
Issue: [#285](https://github.com/yan2005dris-afk/pandorx-harness/issues/285)
Base: `refactor/internal-layout` (creada desde `develop` @ `edfd78f`)
Worktree base: `~/.pandorx/worktrees/refactor-internal-layout`
ADRs previos: [`0013`](../../docs/decisions/0013-folder-structure-bounded-contexts.md), [`0020`](../../docs/decisions/0020-modular-packages-by-capability.md), [`0027`](../../docs/decisions/0027-domain-app-adapters-context-layout.md)

## 1. Descripción y alcance

Migrar incrementalmente el árbol actual de `internal/` y `cmd/pandorx/` hacia una estructura idiomática de Go centrada en paquetes por capacidad/dominio, manteniendo la arquitectura hexagonal solo donde hay polimorfismo real (`internal/provider/`):

```text
pandorx/
├── cmd/
│   └── pandorx/
│       └── main.go              # <100 líneas: construye App y ejecuta internal/cli
├── studio/                      # App Wails (UI + cliente IPC / bindings)
└── internal/
    ├── cli/                     # Comandos (delegate, job, memory, pdd, status...) + formato salida
    ├── tui/                     # Interfaz terminal (consumidor de servicios)
    ├── ipc/                     # Broker/client Unix & Windows + protocolo de suscripción
    ├── sqlite/                  # Conexión, migraciones, PRAGMAs, FTS5 helpers
    ├── state/                   # Tipos transversales pequeños (State, Budget, ArtifactRef)
    ├── workspace/               # 1 paquete plano (initialize.go)
    ├── agents/                  # 1 paquete plano (registry.go, detect.go, manifest.go)
    ├── config/                  # Config, presets, roles, capabilities (antes governance)
    ├── memory/                  # Memoria de proyecto + knowledge + search FTS5/BM25 + recall
    ├── pdd/                     # Tareas, revisiones, aprobaciones, doctor, board
    ├── jobs/                    # Cola, máquina de estados, attempts, workerpool, recovery, eventos
    ├── chat/                    # Sesiones conversacionales y compactación (absorbe context_mgmt)
    ├── runner/                  # Orquestación de flujos, prompts, lineage, receipts, gates, verifier
    └── provider/                # Ports & Adapters real (polimorfismo de proveedores LLM)
        ├── provider.go          # Interface Provider + CapabilityReporter + Materializer
        ├── cliexec/
        ├── claude/
        ├── codex/
        ├── gemini/
        ├── antigravity/
        └── ...
```

**Estrategia de entrega:**
- Rama base dedicada `refactor/internal-layout` en worktree `~/.pandorx/worktrees/refactor-internal-layout`, sin tocar el checkout principal en `develop`.
- Trabajo incremental por Work Units (`WU0..WU14`), moviendo un paquete/dominio por unidad y dejando compilación y tests en verde tras cada unidad.
- Sincronización periódica con `develop` (especialmente al terminar U06 en `develop`) antes de las olas que tocan `ipc/` y `cmd/pandorx/`.

## 2. Mapa de migración (origen → destino)

| Paquete destino | Origen actual |
|---|---|
| `internal/workspace` | `internal/workspace/{domain,app,adapters/fs}` |
| `internal/agents` | `internal/agents/{domain,app/*,adapters/*}` |
| `internal/state` | `internal/shared/domain` (+ helpers pequeños de estado) |
| `internal/sqlite` | `internal/shared/platform/sqlite` (+ helpers compartidos de DB) |
| `internal/ipc` | `cmd/pandorx/job_{unix,windows,subscription,cursor,stdio}*` + `internal/project/adapters/ipc` (cuando entre U06) |
| `internal/config` | `internal/governance/{domain,app/*,adapters/*}` |
| `internal/pdd` | `internal/pdd/{domain,app/*,adapters/*}` |
| `internal/chat` | `internal/chat/{domain,app/*,adapters/*}` + `internal/context_mgmt/{domain,app/*}` |
| `internal/memory` | `internal/project/{app/{knowledge,search,recall,relations,doccache,worklog,profile,inspect,symbols,navigation,wizard,kdd,status},adapters/{sqlite,fs,community,context7,lsp,terminal}}` (separando lo que corresponde a `jobs`) |
| `internal/jobs` | `internal/project/app/delegate_jobs`, tipos `delegate_*` de `internal/project/domain`, `internal/orchestration/app/{delegate,workerpool}`, `internal/orchestration/adapters/delegation` |
| `internal/provider` | `internal/orchestration/adapters/providers/*` + contratos `Provider`, `ProviderCapabilityReporter`, `ProviderMaterializer` |
| `internal/runner` | `internal/orchestration/{domain,app/{run_flow,apply_skills,evals,gates,native_fallback,profiles,report,seal_receipt,show_lineage,telemetry,trace,verifier,verify},adapters/{artifacts,docker,docretriever,embed,fs,git,modelcatalog,process,sqlite}}` |
| `internal/tui` | `internal/orchestration/adapters/tui` |
| `internal/cli` | `cmd/pandorx/*_cmd.go` + `internal/orchestration/adapters/cli` + `internal/pdd/adapters/cli` + `internal/agents/adapters/cli` |
| `cmd/pandorx/main.go` | Composition root (<100 LOC) |

Nota sobre `internal/shared/platform/{storage,distill,executable,pbt,testfake}`:
- `testfake` y `pbt` pasan a `internal/testutil/` (solo helpers de test) o junto al dominio dueño (`pbt` deja de depender en sentido inverso desde `shared`).
- `storage`, `distill` y `executable` se evalúan en Ola 1/3 para integrarse en `internal/state` / `internal/runner` / `internal/platform` sin crear un "cajón de sastre".

## 3. Specs numeradas

- **S1 — Layout por capacidad con nombre propio:** cada paquete de primer nivel en `internal/` representa un dominio/capacidad real; desaparece la repetición de `domain/` (×9), `sqlite/` (×6) y `fs/` (×5).
- **S2 — Hexagonal selectiva:** `workspace`, `agents`, `state` y `chat` son paquetes planos; `provider/` mantiene interfaces y subpaquetes por proveedor; no se añaden interfaces de 1 sola implementación para FS o SQLite embebido.
- **S3 — Fronteras limpias y verificadas:** se corrigen las 3 fugas `app -> adapters` y la inversión `shared/platform/pbt -> orchestration/domain`, con test automático que verifica el grafo de imports (ej. `state` sin dependencias internas; `provider` sin importar `cli`/`tui`; ningún paquete de negocio importando `cli`/`tui`).
- **S4 — `cmd/pandorx` delgado:** `cmd/pandorx/main.go` queda <100 líneas; la lógica IPC pasa a `internal/ipc/` y los comandos Cobra a `internal/cli/`.
- **S5 — Cero regresiones:** cada WU corre `go test ./...` y `go vet ./...` en verde, más compilación cruzada `GOOS=darwin` y `GOOS=windows` para paquetes con archivos específicos de OS (`ipc`, `sqlite`, `provider/cliexec`).
- **S6 — Convivencia con `studio/` y `develop`:** ningún cambio rompe el build ni contratos consumidos por `studio/`; si se usa worktree por WU, cada rama hija nace y se integra en `refactor/internal-layout`.
- **S7 — Documentación y gobierno:** ADR `0051-flat-feature-internal-layout.md` reemplaza operativamente a ADR 0027; `README.md` y docs de estructura reflejan el árbol nuevo al cerrar.
- **S8 — Higiene de worktrees:** todos los worktrees viven bajo `~/.pandorx/worktrees/` y nunca en `/tmp`.

## 4. Contrato de entrada

- Issue [#285](https://github.com/yan2005dris-afk/pandorx-harness/issues/285).
- Estado verificado de `develop` (`edfd78f`) en el worktree `~/.pandorx/worktrees/refactor-internal-layout`.
- Sin cambios de comportamiento ni de esquema SQLite.

## 5. Contrato de salida

- Árbol refactorizado en la rama `refactor/internal-layout` según el layout objetivo.
- ADR 0051 publicado y test de guardias de imports en verde.
- Suite completa `go test ./...` y `go vet ./...` en verde tras cada WU.
- Reducción medible de paquetes en `internal/` (de 113 a ~25-35) y de imports con alias (de 614 a ~0-20).

## 6. Seguridad, resiliencia y pruebas

- Cada WU es estrictamente un movimiento/consolidación sin alterar reglas de negocio ni migraciones SQLite.
- En cada WU:
  - `go test ./...` en el worktree.
  - `go vet ./...` en el worktree.
  - Verificación de ausencia de ciclos y de reglas de frontera mediante test arquitectónico (`internal/arch_guard_test.go` o similar).
  - En WUs con código dependiente de OS (`ipc`, `sqlite`, `provider`, `cli`): `GOOS=windows go vet ./...` y `GOOS=darwin go vet ./...`.
- Jamás se toca la base `~/.pandorx/` del usuario ni el checkout principal en `develop`.

## 7. Archivos afectados

- `docs/decisions/0051-flat-feature-internal-layout.md` (nuevo)
- `docs/decisions/0027-domain-app-adapters-context-layout.md` (marcar Superseded al completar)
- `internal/...` (reorganización incremental por WU)
- `cmd/pandorx/...` (extracción a `internal/ipc` e `internal/cli`)
- `pdd/tasks/internal-layout-refactor.md`, `pdd/plan/internal-layout-refactor.md`

## 8. Unidades propuestas (Work Units)

### WU0 — ADR 0051, guardia de imports y corrección de fugas (S3, S7)
- **Alcance:** redactar ADR 0051, crear test de guardias de arquitectura/imports y corregir las 3 fugas `app -> adapters` + la inversión `shared/platform/pbt -> orchestration/domain`.
- **Riesgo:** bajo.

### Ola 1 — Hojas independientes y piloto (WU1–WU4)
- **WU1 (`internal/workspace`):** colapsar `domain/`, `app/`, `adapters/fs/` en `internal/workspace` (piloto de validación del patrón).
- **WU2 (`internal/agents`):** colapsar `domain/`, `app/*`, `adapters/*` en `internal/agents` (conservando subpaquetes solo si hay aislamiento real).
- **WU3 (`internal/state`):** mover tipos transversales de `internal/shared/domain` a `internal/state` (0 dependencias internas).
- **WU4 (`internal/sqlite`):** mover `internal/shared/platform/sqlite` a `internal/sqlite`.

### Ola 2 — Contextos medianos (WU5–WU8)
- **WU5 (`internal/ipc`):** sincronizar con `develop` (si U06 ya está mergeado) y unificar cliente, cursor, protocolo y broker Unix/Windows en `internal/ipc/`.
- **WU6 (`internal/config`):** consolidar `internal/governance/*` en `internal/config/` (evaluando si `assets` o `mcp` requieren subpaquete).
- **WU7 (`internal/pdd`):** colapsar `internal/pdd/{domain,app/*,adapters/*}` en `internal/pdd/` (revisando acoplamiento con `git` de `pdd_doctor`).
- **WU8 (`internal/chat`):** colapsar `internal/chat/*` absorbiendo `internal/context_mgmt/*`.

### Ola 3 — Núcleo grande (WU9–WU12)
- **WU9 (`internal/memory`):** consolidar memoria de proyecto, knowledge, FTS5/BM25 search, recall, doccache y adaptadores de consulta (`community`, `context7`, `lsp`).
- **WU10 (`internal/jobs`):** consolidar cola, máquina de estados, attempts, workerpool, recovery, eventos y scheduling.
- **WU11 (`internal/provider`):** extraer contratos `Provider` / `CapabilityReporter` / `Materializer` + `cliexec/` + subpaquetes por proveedor (`claude`, `codex`, `gemini`, `antigravity`, `devin`, `junie`, `mcode`, `minimax`, `ollama`, `opencode`, `mock`).
- **WU12 (`internal/runner`):** consolidar `run_flow`, `lineage`, `receipts`, `gates`, `verifier`, `apply_skills`, `report`, `profiles`, `artifacts`.

### Ola 4 — Superficies y cierre (WU13–WU14)
- **WU13 (`internal/tui`):** mover `internal/orchestration/adapters/tui` → `internal/tui`.
- **WU14 (`internal/cli` y `cmd/pandorx`):** mover comandos Cobra a `internal/cli`, reducir `cmd/pandorx/main.go` a <100 líneas, eliminar directorios residuales, actualizar ADR 0027 a *Superseded* y medir métricas finales (paquetes, alias, % exportado).

## 9. Registro de memoria al cerrar

- Registrar decisión duradera vía `pandorx memory remember` apuntando a ADR 0051 y al commit/PR de cierre.
- (Si el sandbox bloquea escritura a SQLite, dejar constancia aquí para ejecución con permiso.)
