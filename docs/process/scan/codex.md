# Codex — detección

Fuente: [developers.openai.com/codex/config-basic](https://developers.openai.com/codex/config-basic),
[config-file/config-reference](https://developers.openai.com/codex/config-file/config-reference),
[agent-configuration/subagents](https://developers.openai.com/codex/agent-configuration/subagents).

Binario: `codex`. Verificado en la máquina de desarrollo: `codex-cli 0.163.0`.

> **Codex no está en el registry de pandorx.** No existe `domain.AgentCodex`
> ni un descriptor. Esta es la pieza nueva de este slice.

---

## 1. Raíz de configuración

| Ámbito | Ruta |
|---|---|
| Usuario | `~/.codex/` |
| Proyecto | `{project}/.codex/` |
| Sistema (Unix) | `/etc/codex/config.toml` |
| Override | `CODEX_HOME` reemplaza `~/.codex` por completo |

Verificado en la máquina de desarrollo: `CODEX_HOME` está sin definir.

## 2. Ubicaciones a detectar

### 2.1 Configuración (escribible)

| Ruta | Kind | Propósito |
|---|---|---|
| `~/.codex/config.toml` | `config` | config global: modelo, sandbox, approval, MCP, features, `[agents]` |
| `{project}/.codex/config.toml` | `config` | overrides de proyecto — **solo si el proyecto es de confianza** |
| `~/.codex/<profile>.config.toml` | `config` | perfiles activados con `--profile` |
| `~/.codex/agents/*.toml` | `config` | subagentes personales (un archivo por agente) |
| `{project}/.codex/agents/*.toml` | `config` | subagentes de proyecto |
| `~/.codex/skills/` | `directory` | skills |
| `~/.codex/rules/*.rules` | `directory` | reglas |
| `~/.codex/plugins/` | `directory` | plugins |
| `~/.codex/hooks.json` | `config` | hooks de lifecycle |
| `~/.codex/AGENTS.md` | `config` | instrucciones globales del agente |

Cada subagente custom **debe** definir `name`, `description` y
`developer_instructions`. `model` y `model_reasoning_effort` son opcionales y
tienen la última palabra sobre el valor heredado.

### 2.2 Estado y credenciales (nunca escribible)

| Ruta | Kind | Contenido |
|---|---|---|
| `~/.codex/auth.json` | `state` | tokens de autenticación de OpenAI |
| `~/.codex/history.jsonl` | `state` | historial de prompts |
| `~/.codex/sessions/` | `state` | sesiones de conversación |
| `~/.codex/models_cache.json` | `state` | caché de catálogo de modelos |

### 2.3 Others (no escaneables / generados)

`logs_*.sqlite`, `goals_*.sqlite`, `memories_*.sqlite`, `queue_*.sqlite`,
`cache/`, `packages/`, `tmp/`, `shell_snapshots/`, `mcp-oauth-locks/`. Son
artefactos internos, no configuración. No se reportan.

## 3. Precedencia de configuración

De mayor a menor:

1. Flags de CLI y `--config` / `-c key=value`
2. Config de proyecto: `.codex/config.toml`, ordenado desde la raíz del
   proyecto hacia el cwd (el más cercano gana) — **solo proyectos de confianza**
3. Perfiles: `~/.codex/<profile>.config.toml` (vía `--profile`)
4. `~/.codex/config.toml`
5. Defaults cloud-managed del workspace
6. `/etc/codex/config.toml` (Unix)
7. Defaults built-in

**Trampa de la slice de apply:** Codex **omite todas las capas de proyecto**
(`.codex/config.toml`, hooks, rules) si el proyecto no está marcado como
confiado. Escribir ahí no produce efecto hasta que el usuario confíe el
proyecto.

## 4. Detección de modelos (contexto)

Codex **sí** expone un catálogo de modelos por runtime, a diferencia de Claude
y Kiro. gentle-ai lo usa en `internal/model/codex_model.go`:

```go
cmd := codexCommand(ctx, codexPath, "debug", "models")
```

- Timeout: 3s. Tope de output: 1MB.
- Filtro: `visibility == "list"` y `supported_in_api != false`.
- Extrae `supported_reasoning_levels` (efforts) y `service_tiers`.
- **Fallback**: si el binario falta, expira, devuelve JSON inválido o viene
  vacío, cae a un catálogo curado estático. Ese fallback es un catálogo de UI,
  no una verdad de runtime.

Verificado en la máquina de desarrollo — `codex debug models` devuelve 5
modelos, de los cuales 3 son `visibility=list`:

| slug | visibility | efforts |
|---|---|---|
| `gpt-6-luna` | `list` | low, medium, high, xhigh, max |
| `gpt-5.6-terra` | `list` | low, medium, high, xhigh, max, ultra |
| `gpt-5.6-luna` | `list` | low, medium, high, xhigh, max |
| `gpt-reserve` | `hide` | — |
| `codex-auto-review` | `hide` | — |

**Esto es detección de modelos, no de agentes.** Son dos mecanismos distintos
(ver `scan.md` §1.1 vs §1.2). Queda fuera del alcance de este slice, pero
queda documentado porque el binario que se detecte es el mismo.

## 5. Verificación en la máquina de desarrollo

```
EXISTS ~/.codex/config.toml
EXISTS ~/.codex/AGENTS.md
EXISTS ~/.codex/hooks.json
EXISTS ~/.codex/auth.json
EXISTS ~/.codex/agents/          (3 .toml)
EXISTS ~/.codex/skills/          (8+ directorios)
EXISTS ~/.codex/rules/default.rules
EXISTS ~/.codex/plugins/cache/
--     {project}/.codex/          (no existe en pandorx)
```

`~/.codex/config.toml` ya contiene `[mcp_servers.codegraph]`, `[features]`,
`[agents]`, `[tui]`, `[projects."..."]` y `[hooks.state]`.

## 6. Estado en el registry de pandorx

**Objetivo de este slice**:

- `domain.AgentCodex` con valor `"codex"`.
- `Binaries: []string{"codex"}`.
- `Root: {Default: "~/.codex", EnvVar: "CODEX_HOME"}`.
- Las ubicaciones de §2, con `auth.json`, `history.jsonl`, `sessions/` y
  `models_cache.json` como `state` (no escribibles).

Nota: el `codex` de `internal/orchestration/adapters/cli_run.go:122` está
comentado — *"Real adapters for OpenCode, Aider, and Codex land in v0.2"*. El
detector de config es independiente del adapter de provider.

### 6.1 Skills: dónde las lee Codex de verdad

La documentación de skills lista un scope `REPO` en `$CWD/.agents/skills` y
`$REPO_ROOT/.agents/skills`, y un scope `USER` en `$HOME/.agents/skills`. Pero
el binario instalado dice otra cosa, y su mensaje de error es explícito:

> *"create discoverable skills in `$CODEX_HOME/skills`, or `~/.codex/skills`
> when `CODEX_HOME` is unset."*

Verificado contra el binario `codex-cli 0.163.0`: la ruta de usuario que el
runtime usa es `$CODEX_HOME/skills`. El registry declara las tres, porque
conviven:

| Ruta | Scope | Evidencia |
|---|---|---|
| `~/.codex/skills` | usuario, la que escribe el runtime | mensaje del binario; `$CODEX_HOME` default |
| `~/.agents/skills` | usuario, scope `USER` de la doc | tabla de build-skills |
| `{project}/.agents/skills` | repositorio, scope `REPO` de la doc | tabla de build-skills |

`~/.agents/skills` existe en la máquina y es un convention compartido entre
agentes, no un path exclusivo de Codex. `~/.codex/skills` tiene además
`_shared/`, que es la convención de gentle-ai.

**Consecuencia:** el scope de proyecto para skills **no** vive dentro de
`.codex/`. Es `.agents/skills`, que no es una capa `.codex/` y por lo tanto no
se carga condicionalmente por trust. Si pandorx escribe skills para Codex, la
decisión entre `$CODEX_HOME/skills` y `.agents/skills` no está tomada y cambia
qué se ve desde un proyecto y qué desde el home.

## 7. Riesgo

`~/.codex/auth.json` contiene credenciales. Kind `state`, no escribible.
`config.toml` es TOML: el merge debe preservar el orden de claves y no
duplicar tablas `[mcp_servers.*]` existentes.
