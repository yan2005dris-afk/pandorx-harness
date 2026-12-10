# Cómo ejecutar pandorx localmente

Referencia práctica del **CLI** (headless) y de la **TUI**. El estado actual de
las interfaces se documenta en [`../pandorx/project-summary.md`](../pandorx/project-summary.md).
La sección desktop que permanece más abajo describe código histórico y debe
tratarse como referencia no vigente: el árbol actual no contiene el entrypoint
Wails.

---

## 1. Requisitos

| Herramienta | Versión | Para qué |
|---|---|---|
| Go | 1.27+ | compilar el CLI y la TUI |
| Node.js | 20+ | solo necesario para el frontend histórico Wails |
| pnpm | 9+ | solo necesario para el frontend histórico Wails |
| Wails CLI | v2.17 | solo necesario para el desktop histórico |

Use only Go to build and run the current CLI/TUI. The Node.js, pnpm and Wails
requirements below apply only to archived desktop instructions.

---

## 2. El CLI

El CLI es una superficie headless y no necesita nada extra. Corre con `go run`
desde la raíz del repo.

### 2.1 Comandos disponibles

```text
pandorx [command]

  agent       Inspect the external coding agents installed on this machine
  capability  Manage the persistent capability catalog
  completion  Generate the autocompletion script for the specified shell
  config      Manage pandorx configurations and API keys
  init        Initialize a pandorx workspace at path (default: current dir)
  lineage     Inspect stored lineages
  run         Execute a flow against providers
  setup       Open the interactive setup and Orchestrator chat
  version     Print the pandorx version
```

### 2.2 Compilar un binario

```bash
go build -o bin/pandorx ./cmd/pandorx
./bin/pandorx --help
```

El binario queda en `bin/`, que ya está en el `.gitignore` del repo.

### 2.3 Recetas

**Ver qué agentes tenés instalados** — la superficie que acabamos de construir:

```bash
# Listado del registry: agentes, binarios y cada ubicación de configuración
go run ./cmd/pandorx agent list

# Detección: instalación, versión, estado gestionado y rutas existentes
go run ./cmd/pandorx agent detect

# Solo un agente
go run ./cmd/pandorx agent detect claude

# MiniMax Code, que es el agente con el que se trabaja en este repo
go run ./cmd/pandorx agent detect mcode

# Machine-readable, para scripts
go run ./cmd/pandorx agent detect --json
```

**Workspace**:

```bash
go run ./cmd/pandorx init            # crea .pandorx/ en el cwd
go run ./cmd/pandorx init /ruta/al/proyecto
```

**Modelos y credenciales** (contexto governance):

```bash
go run ./cmd/pandorx config list-models
go run ./cmd/pandorx config set-key claude sk-ant-...
go run ./cmd/pandorx config set-key openai sk-...
```

**Catálogo de capabilities** (skills, MCP servers, perfiles de agente):

```bash
go run ./cmd/pandorx capability skill list
go run ./cmd/pandorx capability skill register --file=mi-skill.yaml
go run ./cmd/pandorx capability mcp-server list
go run ./cmd/pandorx capability profile list
```

El path de la base bbolt es configurable con `--db` (default `.pandorx/pandorx.db`).

**Ejecutar un flow**:

```bash
go run ./cmd/pandorx run \
  --flow=examples/claude-flow/plan.yaml \
  --task="agregar un endpoint /ping" \
  --provider="claude:opus,claude:sonnet,claude:haiku"
```

Imprime el id del lineage y emite el receipt en JSON.

`--provider` acepta una lista separada por comas, y cada entrada puede llevar
aliases: `mock`, `mock:worker,judge`, `claude`, `claude:worker`,
`antigravity`, `antigravity:worker`. El default es `mock`.

**El `--provider` tiene que cubrir los `provider_ref` del flow.** Un flow declara
sus providers con un `name`, y cada `step` apunta a uno con `provider_ref`. Si
falta un alias, el run falla con `provider_ref "X" not registered`.

**Sin credenciales, usá el mock.** El ejemplo de `examples/claude-flow/plan.yaml`
invoca Claude de verdad y falla con `Credit balance is too low` si no hay saldo.
Para probar el CLI entero sin gastar nada está `examples/mock-flow/plan.yaml`, que
corre los tres roles con el provider in-proceso:

```bash
go run ./cmd/pandorx run \
  --flow=examples/mock-flow/plan.yaml \
  --task="probar el run" \
  --provider="mock:planner,mock:worker,mock:reviewer"
```

Termina en `terminal_state: approved` y emite el receipt con los findings de la
lente.

Tres reglas que valida el parser del flow spec, y que conviene conocer antes de
escribir uno:

- Hace falta al menos un step con `role: orchestrator`.
- Hace falta al menos un step con `role: implementer`.
- Hace falta al menos un step con `role: reviewer` — sin review no hay review
  acotado, y el flow se rechaza.

**Ojo con las rutas relativas:** `--flow` se resuelve contra el working directory
del proceso, no contra el del shell que invocó `go run`. Usá ruta absoluta si
el flow no está en el cwd.

Codex y MiniMax Code todavía no tienen adapter de provider: se detectan como
agentes externos, pero `run` no puede invocarlos todavía. El **agente** es
`mcode` (el CLI) y el **provider** de la API es `minimax`: son dos nombres
distintos, y ninguno de los dos tiene adapter todavía.

**Lineage**:

```bash
go run ./cmd/pandorx lineage list
go run ./cmd/pandorx lineage show <lineage_id>
```

### 2.4 Probar la detección sin tocar tu máquina

`agent detect` es **read-only**: no escribe en ninguna configuración de agente.
Aun así, para probar el comportamiento de relocation sin mover tu config real:

```bash
# Claude Code con el root reubicado
CLAUDE_CONFIG_DIR=/tmp/demo-claude go run ./cmd/pandorx agent detect claude

# Codex con el root reubicado
CODEX_HOME=/tmp/demo-codex go run ./cmd/pandorx agent detect codex

# MiniMax Code con el data dir reubicado
MINIMAX_DATA_DIR=/tmp/demo-mcode go run ./cmd/pandorx agent detect mcode
```

Las rutas de `~/.claude/**` se inspeccionan bajo `/tmp/demo-claude`, mientras que
`~/.claude.json` **se queda** en el home: el match de relocation es por frontera
de path, no por prefijo de string.

Lo mismo pasa con MiniMax Code: las rutas de usuario se inspeccionan bajo
`/tmp/demo-mcode`, y las de **proyecto** (`.mcp.json`, `.minimax/skills`,
`.agents/skills`, `AGENTS.md`) se quedan en el workspace, porque no viven bajo
el root.

---

## 3. La TUI

La TUI inicial se abre con:

```bash
go run ./cmd/pandorx setup
```

Su menú permite instalar configuración en agentes, detectarlos, configurar
modelos por rol, administrar proveedores y credenciales, abrir el chat con el
Orquestador o salir. En el chat se conversa con el Orquestador para ejecutar un
flujo, y se muestra un monitor de ejecución junto a la conversación.

La implementación vive en `internal/orchestration/adapters/tui/`; el comando
está en `cmd/pandorx/setup_cmd.go`.

La opción **Chat con el Orquestador (Ejecutar Flujo)** vuelve al menú desde
cualquier punto del setup y abre la conversación. El chat integra la captura de
mensajes, comandos rápidos y el flujo de ejecución; no es una interfaz aparte ni
un cliente de escritorio.

### 3.1 Una máquina con un solo proveedor

**Antigravity no pide API key.** El agente lleva su propia sesión, así que una
máquina que solo tiene Antigravity puede configurar los cuatro roles y ejecutar
el flujo entero sin ninguna credencial.

La pantalla de **Roles y Modelos** es un checklist de tres niveles —rol → agente
→ modelo— y cada rol lleva **su propio modelo**. Un solo proveedor puede servir
a los cuatro roles con cuatro modelos distintos: Argon al orquestador, Flash
al implementador, Claude 5.5 al revisor. La lista de modelos sale de la fuente
del agente (`agy models`) cuando responde, y del catálogo de pandorx cuando no;
la pantalla siempre dice de dónde salió la lista.

**Si a un rol le falta la credencial, pandorx lo dice.** El chat no arranca el
flujo formal con un mensaje genérico: nombra el rol, el proveedor cuya clave
falta y el comando que la guarda (`pandorx config set-key <proveedor> <clave>`).
Un rol que apunta a un id que el catálogo no conoce también se dice, con el rol
y el id, porque el runtime se deduce del catálogo.

En el chat, un mensaje normal es una conversación con el modelo del orquestador;
un mensaje que empieza con `req-` es el **flujo formal** completo
(orquestador → planificador → implementador → revisor con cuatro lentes).

## 4. Desktop histórico (Wails; no disponible en el árbol actual)

El resto de esta sección describe una implementación anterior. Los comandos y
rutas `cmd/pandorx-gui` ya no existen en el árbol actual; no ejecutar estas
recetas como instrucciones vigentes.

### 4.1 Requisitos de sistema

El desktop necesita las librerías de WebKitGTK. En Arch:

```bash
pacman -S webkit2gtk-4.1 gtk3
```

En Debian/Ubuntu:

```bash
sudo apt install libwebkit2gtk-4.1-dev build-essential
```

### 4.2 Modo desarrollo

```bash
cd cmd/pandorx-gui/frontend
pnpm install --frozen-lockfile
cd ../..
wails dev
```

`wails dev` levanta el backend Go y el dev server de Vite con hot reload.

### 4.3 Build de producción

```bash
cd cmd/pandorx-gui/frontend
pnpm install --frozen-lockfile
pnpm build          # typecheck + vite build
cd ../..
wails build -tags "desktop,production,webkit2_41"
```

El ejecutable queda en `build/bin/pandorx-gui`.

### 4.4 Frontend por separado

Para iterar solo en la UI, con el backend ya corriendo:

```bash
cd cmd/pandorx-gui/frontend
pnpm dev         # vite en 127.0.0.1
pnpm typecheck   # tsc --noEmit
pnpm test        # vitest
```

### 4.5 Funciones expuestas al frontend

Los bridges Wails son la superficie programable de la app. Cada método público
de `cmd/pandorx-gui/app.go` es callable desde TypeScript.

| Bridge | Método | Qué hace |
|---|---|---|
| **Orchestration** | `RunFlow(req)` | Ejecuta un flow y devuelve el resultado |
| | `GetLineage(id)` | Devuelve un lineage almacenado |
| | `Ping()` | Verifica que el bridge está vivo |
| **Governance** | `ListModels()` | Catálogo de modelos soportados |
| | `SetAPIKey(provider, key)` | Guarda una API key |
| | `GetAPIKey(provider)` | Lee una API key |
| | `AddCustomModel(entry)` | Agrega un modelo custom |
| | `GetRoleAssignments()` | Lee las asignaciones de rol |
| | `SetRoleAssignments(assignments)` | Escribe las asignaciones de rol |
| | `GetCombinedCatalog()` | Catálogo con custom + soportados |
| **Chat** | `SendChatMessage(req)` | Envía un mensaje al chat |
| | `ListChatMessages(limit)` | Historial de la sesión |
| | `ClearChatSession()` | Limpia la sesión activa |
| | `GetActiveSession()` | Id de la sesión activa |
| **Workspace** | `GetWorkspaceDir()` | Directorio del workspace |
| | `InitWorkspace()` | Crea el `.pandorx/` |
| | `RecordWorkspace()` | Persiste el workspace |

Las implementaciones viven en `internal/*/adapters/desktop.go`; `app.go` solo
las reexpone.

### 4.6 Nota sobre el frontend

El frontend es una app React + Vite + TypeScript dentro de
`cmd/pandorx-gui/frontend/`. `wails generate module` regenera los bindings de
TypeScript después de cambiar un bridge:

```bash
cd cmd/pandorx-gui/frontend && pnpm wails:generate
```

---

## 5. Tests

```bash
go test ./... -count=1                              # todo el repo
go test ./internal/agents/... -count=1              # solo el contexto de agentes
go test ./internal/agents/... -run TestRegistry -v  # un test puntual
go vet ./internal/agents/... ./cmd/pandorx
gofmt -l internal/ cmd/
```

El frontend tiene su propia suite:

```bash
cd cmd/pandorx-gui/frontend && pnpm test && pnpm typecheck
```

---

## 6. Límites conocidos

- **El "apply" de configuración de agentes.** `agent detect` es read-only; nada
  escribe todavía configuración de pandorx en un agente. Ver
  [`../process/scan/scan.md`](../process/scan/scan.md) §4.4.
- **Adapter de provider para Codex.** Claude Code, Antigravity y Gemini ya
  tienen adapter; Codex se detecta como agente externo pero todavía no se puede
  usar como provider de un flow.
- **Credential store.** Hoy las API keys se persisten en texto plano en
  `.pandorx/config.json`; el puerto de keystore/keychain está pendiente.
- **Documentación Wails antigua.** Los puentes y frontend descritos en la sección
  histórica no están presentes en el árbol actual.
