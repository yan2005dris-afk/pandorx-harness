# Scan — Detección de agentes instalados

Proceso: cómo detectamos qué agentes de IA están instalados en la máquina, qué
carpetas usan para su configuración, y qué rutas son escribibles por pandorx.

Alcance de esta iteración: **Claude Code, Codex, Antigravity y MiniMax Code**.

---

## 1. Cómo lo hace gentle-ai (referencia)

gentle-ai usa **dos mecanismos distintos**, y esa distinción es la clave para no
copiar un error.

### 1.1 `ScanConfigs` — stat de directorios (pantalla "Detected Configs")

`internal/system/config_scan.go` (v4.2.0) mantiene una **tabla literal** de
rutas y hace `os.Stat` sobre cada una:

```go
func knownAgentConfigDirs(homeDir string) []ConfigState {
	return []ConfigState{
		{Agent: "claude-code", Path: filepath.Join(homeDir, ".claude")},
		{Agent: "opencode",    Path: filepath.Join(homeDir, ".config", "opencode")},
		{Agent: "antigravity", Path: filepath.Join(homeDir, ".gemini", "antigravity-cli")},
		// ... 17 entradas en total
	}
}

func ScanConfigs(homeDir string) []ConfigState {
	states := knownAgentConfigDirs(homeDir)
	for idx := range states {
		info, err := os.Stat(states[idx].Path)
		if err != nil {
			continue          // ausente
		}
		states[idx].Exists = true
		states[idx].IsDirectory = info.IsDir()
	}
	return states
}
```

El render en `internal/tui/screens/detection.go` es:

```go
indicator := styles.ErrorStyle.Render("missing")
if config.Exists {
	indicator = styles.SuccessStyle.Render("present")
}
```

**Limitación que ya verificamos empíricamente:** `present` significa "el
directorio existe", **no** "el agente está instalado". En la máquina de
desarrollo, `gemini-cli`, `windsurf`, `hermes` y `antigravity` aparecen como
`present` aunque no tienen ejecutable en el `PATH`. Un directorio de
configuración puede crearlo una IDE, o a mano.

Por eso gentle-ai tiene una segunda detección.

### 1.2 `DiscoverInstalled` / `DiscoverSelected` — binario + config dir

`internal/agents/discovery.go` es la detección **canónica** (la de sync y
upgrade). Cada adapter implementa `Detect()`:

```go
func (a *Adapter) Detect(_ context.Context, homeDir string) (bool, string, string, bool, error) {
	configPath := ConfigPath(homeDir)
	binaryPath, err := a.lookPath("opencode")
	installed := err == nil          // binario en PATH
	stat := a.statPath(configPath)
	...
	return installed, binaryPath, configPath, stat.isDir, nil
}
```

Y `DiscoverSelected` lo **intersecta** con la selección persistida en
`~/.gentle-ai/state.json` (`installed_agents`):

```go
func DiscoverSelected(reg *Registry, homeDir string) []InstalledAgent {
	scope := ReadSelectionScope(homeDir)   // lee state.json
	...
	installed := DiscoverInstalled(reg, homeDir)
	// solo los agentes que el usuario seleccionó
}
```

### 1.3 La pantalla "Tools" — otro mecanismo

En la **misma pantalla** de detección hay una sección "Tools" que sí usa
binarios (`internal/system/tools.go`):

```go
func DetectTools(ctx context.Context, names []string) map[string]ToolStatus {
	for _, name := range names {
		path, err := exec.LookPath(name)
		status := ToolStatus{Name: name, Installed: err == nil}
		...
	}
}
```

Lista probeada: `git`, `curl`, `node`, `go` + los package managers de Linux.

**Conclusión:** "Detected Configs" (directorios) y "Tools" (binarios) son
mecanismos distintos en la misma pantalla. La pantalla "Detected Configs" es
**informativa**, no es la fuente de verdad.

### 1.4 `defaultAgentsFromDetection` — pre-selección

`internal/cli/validate.go` usa `state.Exists` para **pre-seleccionar** los
agentes en el instalador. Si ninguno existiera, cae a `catalog.AllAgents()`
completo.

---

## 2. Qué tomamos de gentle-ai y qué no

| Concepto | gentle-ai | pandorx (decisión) |
|---|---|---|
| Fuente de verdad de "instalado" | `DiscoverSelected` (binario ∩ state) | idem: **binario** + config dir |
| "Detected Configs" | stat de directorios | se mantiene como reporte informativo, **no** decide instalación |
| Directorio de config | tabla hardcodeada `knownAgentConfigDirs` | tabla hardcodeada por agente, con **resolución por reglas documentadas** (ver §3) |
| Ubicación de escritura | aplicar config del ecosistema | solo dentro de un bloque propio de pandorx, nunca sobreescritura |
| Detección de modelos | probe de runtime por agente | fuera de alcance de este slice |

### 2.1 La decisión de fondo

Para pandorx, "instalado" debe significar **usable para delegar roles**. Un
directorio de config sin binario no sirve para nada en un flow. Por lo tanto:

- **Estado de instalación** → `LookPath` del binario (fuente de verdad).
- **Directorios de configuración** → stat, reportado por separado, con marca
  de escribible/no escribible.
- **Una ruta que no se pudo inspeccionar** → `unknown`, nunca `ausente`.
  Un `os.Stat` que falla por permisos no es evidencia de ausencia.

Esto ya está implementado en `internal/agents/application/detect/service.go`:
`domain.ConfigLocation.ProbeError` existe exactamente para ese caso, y
`domain.Detection.ManifestError` para el estado "gestionado".

---

## 3. Reglas de resolución de rutas

Cada agente tiene su propia lógica. No hay una regla universal.

### 3.1 Override por variable de entorno

| Agente | Variable | Efecto |
|---|---|---|
| Claude Code | `CLAUDE_CONFIG_DIR` | reemplaza `~/.claude` por completo (settings, historial, plugins) |
| Codex | `CODEX_HOME` | reemplaza `~/.codex` por completo |
| MiniMax Code | `MINIMAX_DATA_DIR` | reemplaza `~/.minimax` por completo (config, skills, MCP, estado) |

Verificado en la máquina de desarrollo: las tres están **sin definir**, así que
rigen los defaults. La detección debe leerlas de todas formas.

Antigravity no tiene variable de relocalización declarada: su root por
defecto es `~/.gemini/antigravity-cli` y la resolución por markers vive en
§3.2.

### 3.2 Rutas alternativas (layout migrado)

- **Antigravity**: hay tres roots posibles. `~/.gemini/config/` (con marker
  `.migrated`), `~/.gemini/antigravity/` (2.0), `~/.gemini/antigravity-cli/`
  (CLI). La resolución mira un marker de migración primero.
- **Kimi**: `~/.kimi-code` (layout v0.11+) con fallback a `~/.kimi`.

### 3.3 Precedencia de configuración (para la futura slice de "apply")

Cada agente resuelve sus valores con una precedencia propia. Esto importa
cuando pandorx escriba: hay que saber qué archivo gana.

- **Claude Code**: managed > `--settings` > `settings.local.json` >
  `settings.json` (proyecto) > `settings.json` (usuario).
- **Codex**: flags/`--config` > `.codex/config.toml` (proyecto) > profile >
  `~/.codex/config.toml` > cloud-managed > `/etc/codex/config.toml` > defaults.
- **Antigravity**: `settings.json` global + overrides por flag de CLI.

---

## 4. Estructura de la detección en pandorx

### 4.1 Capas

```text
internal/agents/
├── domain/agent.go                 tipos puros: AgentID, Detection, ConfigLocation
├── application/detect/service.go   servicio de aplicación + ports (Environment, Manifest)
└── adapters/
    ├── host.go                     Environment real (LookPath, Stat, probe de --version)
    ├── host_registry.go            REGISTRY: tabla de descriptores por agente
    └── cli.go                      `pandorx agent list` / `pandorx agent detect`
```

### 4.2 El registry es la única fuente de verdad

`adapters/host_registry.go` es el lugar donde vive la tabla de rutas. El
servicio de aplicación no conoce ninguna ruta: recibe `[]Descriptor` y las
resuelve. Eso permite testear con descriptores falsos sin tocar el disco.

`Descriptor`:

```go
type Descriptor struct {
	ID          domain.AgentID
	DisplayName string
	Binaries    []string          // se resuelven con LookPath
	Locations   []LocationSpec    // rutas a inspeccionar
}
```

`LocationSpec` acepta dos placeholders: `~` (home) y `{project}` (workspace).

### 4.3 Los tres tipos de ubicación

`domain.LocationKind` separa lo que se puede tocar de lo que no:

| Kind | Significado | Ejemplo |
|---|---|---|
| `config` | archivo de configuración que el agente lee | `~/.claude/settings.json` |
| `state` | sesión o credenciales — **nunca** escribible | `~/.claude.json`, `~/.codex/auth.json` |
| `directory` | directorio de extensiones | `~/.claude/skills`, `~/.claude/agents` |

El invariante está protegido por un test: `TestRegistryNeverWritesStateLocations`
falla el build si alguna ubicación de kind `state` aparece como writable.

### 4.4 Estado del registry

**Ya existe** (slice `pdd/tasks/agent-registry-detection.md`):

- Dominio, servicio de aplicación con sus ports, tabla de descriptores.
- `pandorx agent list` y `pandorx agent detect` con salida humana y `--json`.
- Seam de estado gestionado: `~/.pandorx/agents/manifest.json`.

**Objetivo de este slice**:

- [x] Agregar **Codex** al registry (no existía: `domain.AgentCodex` tampoco).
- [x] Cambiar el alcance del registry a Claude / Codex / Antigravity.
- [x] Corregir las rutas de Antigravity según la documentación oficial
      (apuntaba a `~/.gemini/antigravity-cli/mcp_config.json` para el scope
      de proyecto, cuando la doc dice `.agents/mcp_config.json`).
- [x] Completar las ubicaciones de Claude, Codex y Antigravity.
- [x] Soportar `CLAUDE_CONFIG_DIR` y `CODEX_HOME`: el root de configuración
      puede moverse, y una detección que no lo contemple reportaría toda
      ubicación como ausente en una máquina que lo reubica.

**Pendiente para la slice de "apply"**:

- [x] Decidir qué se escribe y en qué scope (usuario o proyecto), con la
      evidencia que la detección ya provee. La decisión está en
      [`../apply/apply.md`](../apply/apply.md): **dos capas** — global (el agente
      orquestador y las capabilities de la máquina, en el scope de usuario) y de
      proyecto (el conocimiento del negocio, en el scope del repo). La capa de
      entrada es `.agents/`; `.pandorx/` queda con el estado y los derivados.

El documento [`capabilities.md`](./capabilities.md) contrasta qué significa la
misma capacidad en cada agente, cuál es portable y cuál no.

Para los comandos concretos con los que probar esta detección, ver
[`../../app/README.md`](../../app/README.md) §2.3.

---

## 5. Verificación

El probe de versión debe seguir siendo **acotado en las dos ejes**, porque
detecta binarios externos y un binario colgado o verboso no puede colgar el
scaneo:

- **Tiempo**: timeout de 10s (`versionTimeout`).
- **Output**: buffer capado a 8KB (`maxVersionOutputBytes`).
- **Descendientes**: `cmd.WaitDelay = 2s` cierra los pipes que un descendiente
  que heredó el stdout pueda tener abiertos. Sin esto, un probe mataba solo al
  hijo directo y el pipe quedaba abierto → el probe se colgaba los 10s.
- **Atribución**: un timeout se reporta como timeout, no como el error crudo
  de exec ("signal: killed").
- **Higiene de terminal**: el texto producido por el binario externo se
  sanitiza (`sanitizeAgentText`) para que no pueda inyectar secuencias de
  escape ni falsear una línea del reporte.

Los tests que cubren estos bounds existen en
`internal/agents/adapters/host_version_probe_bounds_test.go` y
`internal/agents/adapters/cli_report_safety_test.go`.

---

## 6. Documentos por agente

- [`claude.md`](./claude.md) — Claude Code
- [`codex.md`](./codex.md) — Codex
- [`antigravity.md`](./antigravity.md) — Antigravity
- [`mcode.md`](./mcode.md) — MiniMax Code

Documento transversal:

- [`capabilities.md`](./capabilities.md) — qué capability significa lo mismo en
  cada agente, cuál es portable y cuál no, y el modelo de consolidación (una fuente
  canónica + referencias, sin copiar la misma config en tres lugares)

---

## 7. Referencias

**Fuente de la referencia gentle-ai** — tag `v4.2.0` (el binario instalado en
la máquina de desarrollo). El working tree local de `~/Documentos/GitHub/gentle-ai`
está en `v2.6.0-170` y tiene una tabla de **16** agentes (sin `conductor`) y
resuelve Kimi sin el fallback a `~/.kimi-code`. **Portar desde el tag, no
desde el working tree.**

- `internal/system/config_scan.go` — `knownAgentConfigDirs`, `ScanConfigs`
- `internal/system/tools.go` — `DetectTools`
- `internal/system/detect.go` — `Detect`
- `internal/agents/discovery.go` — `DiscoverInstalled`, `DiscoverSelected`
- `internal/cli/validate.go` — `defaultAgentsFromDetection`
- `internal/tui/screens/detection.go` — render de "Detected Configs"

**Documentación oficial de los agentes** — ver cada documento por agente.
