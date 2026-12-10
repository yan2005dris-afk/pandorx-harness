# ADR 0028: Retirar el override de Provider/Modelo de rol por proyecto

- **Status:** Accepted
- **Date:** 2026-11-21
- **Supersedes:** La parte de modelo por proyecto de `tui-scoped-role-configuration` (archivada en `pdd/archive/tui-scoped-role-configuration.md`)
- **Context:** Resolución de roles en `LayeredCatalog`, TUI de setup, migración de bases de proyecto

## Contexto

La tarea `tui-scoped-role-configuration` introdujo la capacidad de sobre-escribir el Provider y Model de un rol a nivel de proyecto (`ScopeProject`). En la práctica, esto causó problemas:

1. Filas `agent_profile` mínimas (solo id, version, provider, model) en la base del proyecto duplicaban perfiles globales y, al dar prioridad al proyecto, resolvían roles a providers incorrectos.
2. Claude como implementer no puede escribir en los workers, haciendo fallar cada job.
3. La especialización por proyecto de **skills, MCP servers y tool allowlist** es útil y no debería retirarse.

## Decisión

Provider y Model de un rol salen **SIEMPRE** del catálogo global. Las cambios son:

1. **`mergeAgentProfiles`** ignora Provider y Model del perfil del proyecto.
2. **TUI** elimina `ConfigScope`, `ScopeProject` y `ScopeGlobal`; la pantalla de modelos solo escribe al catálogo global.
3. **Migración idempotente** al abrir la base del proyecto: elimina filas mínimas y vacía Provider/Model en filas con contenido adicional.
4. **`workspaceRoleIDs`** filtra perfiles mínimos para no marcarlos como `RoleSourceWorkspace`.

La especialización por proyecto de skills, MCP servers, tool allowlist y descripción **no cambia**.

## Consecuencias

- Un proyecto con `implementer → claude/claude-sonnet-4-6` en su base ahora resuelve `implementer` al provider/modelo global.
- La migración es segura: solo borra filas que no tienen contenido útil más allá del override.
- `list_roles` reporta `source: global` para roles cuyo override fue limpiado.
- La TUI es más simple: un solo camino para configurar roles.
