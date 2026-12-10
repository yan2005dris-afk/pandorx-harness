# Superficie de la app

Qué funciones existen y desde dónde se llaman. Las superficies actuales son el
**CLI** (Cobra) y la **TUI** (Bubble Tea). Las secciones de desktop Wails más
abajo son documentación histórica; no hay entrypoint desktop en el árbol actual.

Para los comandos concretos y cómo probarlos, ver [`README.md`](./README.md).

---

## 1. CLI

Cada subcomando delega en el inbound adapter de su contexto acotado.

| Comando | Contexto | Adapter inbound | Qué hace |
|---|---|---|---|
| `pandorx init [path]` | workspace | `internal/workspace/application/initialize_workspace` | Crea el workspace `.pandorx/` |
| `pandorx run --flow=... --task=...` | orchestration | `internal/orchestration/adapters/cli_run.go` | Ejecuta un flow y emite el receipt |
| `pandorx lineage list\|show\|review` | orchestration | `internal/orchestration/adapters/cli_lineage.go` | Inspecciona lineages almacenados y re-ejecuta su revisión |
| `pandorx agent list\|detect` | agents | `internal/agents/adapters/cli.go` | Detecta agentes externos instalados (Claude Code, Codex, Antigravity, MiniMax Code) |
| `pandorx config list-models\|set-key` | governance | `cmd/pandorx/config_cmd.go` | Catálogo de modelos y API keys |
| `pandorx capability skill\|mcp-server\|profile` | governance | `cmd/pandorx/capability_cmd.go` | Catálogo persistente de capabilities |
| `pandorx version` | — | `cmd/pandorx/main.go` | Versión |
| `pandorx setup` | orchestration / TUI | `cmd/pandorx/setup_cmd.go` | Abre el menú TUI de configuración y chat |

### 1.1 `agent detect` — el detalle

Es la superficie más rica. Por cada agente reporta:

| Campo | Significado |
|---|---|
| `status` | `installed` si se encontró el binario, `not_installed` si no |
| `executable_path` | Ruta resuelta del binario en el `PATH` |
| `version` | Primera línea de su `--version` |
| `version_error` | Si el probe falló, el error; el agente sigue siendo `installed` |
| `managed` | Si pandorx ya le aplicó configuración; `null` = desconocido |
| `manifest_error` | Si el manifest no se pudo leer, el error |
| `locations[]` | Cada ubicación de configuración, con su `kind` y su `writable` |

Cada `location` trae `path`, `kind` (`config`, `state`, `directory`),
`exists`, `is_dir`, `writable`, `purpose` y `probe_error`.

**Reglas de la salida:**

- Un path que no se pudo inspeccionar es `exists: false` con `probe_error`
  poblado. Es **desconocido**, no ausente.
- Un `kind: state` nunca es writable. Un test falla el build si lo es.
- El texto que produce el binario del agente se sanitiza antes de llegar a la
  terminal: no puede inyectar secuencias de escape.

### 1.2 Contratos de los providers de flow

`pandorx run` resuelve providers por nombre con `--provider`, que acepta una
lista separada por comas. Cada entrada puede llevar aliases con `nombre:alias`.

| Selector | Provider real | Notas |
|---|---|---|
| `mock` | mock in-proceso | El default. No necesita binario |
| `mock:worker,judge` | mock | Varios mocks, cada uno con su alias |
| `claude` | Claude Code CLI | Shella a `claude --print --output-format text` |
| `claude:worker` | Claude Code CLI | Varias instancias del mismo provider |
| `antigravity` | Antigravity CLI | Shella a `agy` |
| `antigravity:worker` | Antigravity CLI | Con alias |
| `gemini` | Gemini | Disponible en los bridges de chat y desktop, no en el CLI de `run` |
| `<alias>` suelto | mock con ese nombre | Atajo de desarrollo |

**Codex y MiniMax Code todavía no tienen adapter de provider.** El contexto
`agents` los detecta como agentes externos, pero `run` no puede invocarlos
como provider todavía.

Ojo con los dos nombres: el **agente** que se detecta es `mcode` (el CLI), y
el **provider** de la API en el contexto governance es `minimax`. Son dos
cosas distintas y ninguna de las dos tiene adapter todavía.

El adapter de Claude usa `--print --output-format text --model <model>` y deja
que el modelo responda en la forma que el caller le pida (por ejemplo, JSON
para los findings de un lens). El output estructurado por provider
(`--output-format json` + `--json-schema`) queda para v0.2.

---

## 2. TUI (Bubble Tea)

El comando `pandorx setup` abre el menú de la TUI implementada en
`internal/orchestration/adapters/tui/`. El menú permite instalar configuración
en agentes, detectarlos, configurar modelos por rol, gestionar proveedores y
credenciales, entrar al chat con el Orquestador o salir.

El chat es una pantalla funcional de esa misma TUI. Conversa con el Orquestador,
inicia el flujo conversacional y muestra un monitor de ejecución junto a la
conversación. No debe confundirse con la anterior interfaz Wails descrita en la
sección histórica.

## 3. Desktop histórico (Wails; no disponible en el árbol actual)

El desktop expone cuatro bridges. Cada método público de `cmd/pandorx-gui/app.go`
es callable desde TypeScript.

### 2.1 Orchestration — `internal/orchestration/adapters/desktop.go`

| Método | Firma | Devuelve |
|---|---|---|
| `RunFlow` | `(req RunFlowRequest)` | `(*FlowRunResult, error)` |
| `GetLineage` | `(lineageID string)` | `(*domain.Lineage, error)` |
| `Ping` | `()` | `string` |

### 2.2 Governance — `internal/governance/adapters/desktop.go`

| Método | Firma | Devuelve |
|---|---|---|
| `ListModels` | `()` | `([]govdomain.ModelCatalogEntry, error)` |
| `SetAPIKey` | `(provider, key string)` | `error` |
| `GetAPIKey` | `(ctx, provider string)` | `(string, error)` |
| `AddCustomModel` | `(entry govdomain.ModelCatalogEntry)` | `error` |
| `GetRoleAssignments` | `()` | `(govdomain.RoleAssignments, error)` |
| `SetRoleAssignments` | `(assignments govdomain.RoleAssignments)` | `error` |
| `GetCombinedCatalog` | `(ctx)` | `([]govdomain.ModelCatalogEntry, error)` |

### 2.3 Chat — `internal/chat/adapters/desktop.go`

| Método | Firma | Devuelve |
|---|---|---|
| `SendChatMessage` | `(req ChatSendRequest)` | `(*ChatSendResult, error)` |
| `ListChatMessages` | `(limit int)` | `([]chdomain.ChatMessage, error)` |
| `ClearChatSession` | `()` | `(string, error)` |
| `GetActiveSession` | `()` | `string` |

### 2.4 Workspace — `internal/workspace/adapters/desktop.go`

| Método | Firma | Devuelve |
|---|---|---|
| `GetWorkspaceDir` | `()` | `string` |
| `InitWorkspace` | `()` | `error` |
| `RecordWorkspace` | `()` | `error` |

### 2.5 Ciclo de vida de la app

| Evento Wails | Qué corre |
|---|---|
| `Startup(ctx)` | Injecta el contexto en los cuatro bridges y resuelve el workspace |
| `Shutdown(ctx)` | Cierra los recursos |
| `DOMContentLoaded` | Monta el frontend |

### 2.6 Regenerar los bindings

Después de cambiar un bridge, los tipos de TypeScript se regeneran:

```bash
cd cmd/pandorx-gui/frontend && pnpm wails:generate
```

---

## 4. Contexto acotado y puertos (inventario histórico)

Los contexts no se hablan entre sí. Cada uno expone puertos y recibe
adaptadores. Esta es la regla que sostiene el diseño:

```text
internal/agents/          agentes externos: detección, config, adapters
internal/chat/            chat sobre run_flow
internal/governance/      config, capabilities, roles, API keys
internal/orchestration/   flows, lineage, receipts, providers
internal/shared/          tipos compartidos, bbolt
internal/workspace/       init del workspace
```

| Contexto | Puerto de entrada | Implementación host |
|---|---|---|
| `agents` | `Environment`, `Manifest` | `internal/agents/adapters/host.go` |
| `workspace` | — | Adapter de workspace; no asumir bridge desktop vigente |
| `governance` | `ConfigStore`, `Repository` | Adapters del contexto; no asumir bridge desktop vigente |
| `orchestration` | `Provider` | `internal/orchestration/adapters/providers/` |
| `chat` | `FlowRunner`, `Repository` | Servicio conversacional; el acceso TUI usa el adapter actual |

Un ejemplo concreto de la regla: `internal/agents` define el puerto
`Environment` (home, lookPath, exists, isDir, version, env) y el adapter host
lo implementa contra el sistema real. El servicio de aplicación nunca importa
`os/exec` directamente, y por eso los tests pueden correr sin un binario de
agente en la máquina.

---

## 4. Dónde vive el estado

| Qué | Dónde |
|---|---|
| Catálogo de capabilities, lineages | `.pandorx/pandorx.db` (bbolt) |
| Config de governance y API keys | `.pandorx/config.json` |
| Manifest de agentes gestionados | `~/.pandorx/agents/manifest.json` |
| Estado del workspace | `.pandorx/` |

Las rutas de bbolt son configurables con `--db`.
