# Plan: Endurecer invocaciones CLI de proveedores

Status: review

## 1. Descripción y alcance
Endurecer invocaciones CLI de proveedores

Tamaño estimado: M (~100-400 líneas).
Estrategia de entrega: Single Pull Request a `develop`, diff máximo 600 líneas.

## 2. Dependencias previas
- internal/orchestration/adapters/providers/cliexec/cliexec.go

## 3. Specs numeradas
- **S1**: Workspace correcto — Claude y mcode ejecutan el proceso desde ProviderRequest.WorkspaceDir; el comportamiento de Codex, Junie y antigravity se conserva.
- **S2**: Prompt fuera de argv cuando el CLI lo soporta — Claude y Codex reciben el prompt por stdin tanto en sesiones nuevas como al reanudar; se conserva el contrato JSON y prompts que empiezan con guion.
- **S3**: Credencial Junie fuera de argv — No pasar JUNIE_API_KEY en --auth. Pasar la credencial por entorno y preservar la precedencia del valor APIKey explícito respecto a ExtraEnv; no afirmar aislamiento frente a procesos del mismo usuario.
- **S4**: Contratos protegidos por pruebas — Añadir o ajustar pruebas que inspeccionen argv, stdin, cwd y entorno para las cuatro adaptaciones; no alterar aider, OpenCode, políticas de aprobación, ni el formato de tarea de Junie.
- **S5**: Límites de verificación reportados con precisión — Correr suites afectadas, go test ./..., go vet ./..., formato y diff-check; distinguir ejecución de binarios con login válido de checks unitarios o CLI sin credenciales.

## 4. Contrato de entrada
ProviderRequest con Prompt, WorkspaceDir y SessionID; la configuración Junie puede aportar APIKey y ExtraEnv.

## 5. Contrato de salida
El adaptador mantiene el mismo resultado/sesión, ejecuta desde el workspace, envía el prompt por stdin cuando está soportado y nunca coloca la API key Junie en argv.

## 6. Seguridad y resiliencia
No exponer secretos en argv ni ampliar datos persistidos. El entorno de proceso no se presenta como frontera de aislamiento contra procesos del mismo usuario.
- Destructive Testing Plan:
  Pruebas con ejecutables fake y directorios efímeros; cualquier prueba de CLI real usará prompt trivial y no modificará repositorios del usuario.

## 7. Archivos afectados
- `internal/orchestration/adapters/providers/claude/claude.go`
- `internal/orchestration/adapters/providers/claude/claude_session_test.go`
- `internal/orchestration/adapters/providers/codex/codex.go`
- `internal/orchestration/adapters/providers/codex/codex_test.go`
- `internal/orchestration/adapters/providers/junie/junie.go`
- `internal/orchestration/adapters/providers/junie/junie_test.go`
- `internal/orchestration/adapters/providers/mcode/mcode.go`
- `internal/orchestration/adapters/providers/mcode/mcode_test.go`
- `pdd/progress/harden-provider-cli-invocation.md`
- `pdd/tasks/harden-provider-cli-invocation.md`


## 8. Verificación y evidencia

- T1 completada: `origin/develop` actualizado a `c2cadfa1664a89a399a291385326d5399d08289d`; el worktree fue rebasado sin conflictos y los cambios existentes se preservaron.
- T2 completada: Claude y Codex envían el prompt por stdin; Claude y mcode fijan `Dir` al workspace; Junie no pasa la clave por argv y su `APIKey` explícito prevalece sobre entradas conflictivas de `ExtraEnv`. Se añadió prueba de esa precedencia.

| Check | Resultado | Estado |
|---|---|---|
| `go test ./... -count=1` | Exit 0; todos los paquetes pasaron; `cmd/pandorx` 122.534s. | passed |
| `go vet ./...` | Exit 0; sin diagnósticos. | passed |
| `gofmt -d` en los ocho archivos Go afectados | Sin salida. | passed |
| `git diff --check` | Exit 0; sin diagnósticos. | passed |
| Codex CLI con prompt por stdin | Según ejecución manual registrada al preparar el cambio: respondió `PONG`, incluyendo lectura desde stdin. | passed |
| Junie sin `--auth` | Según ejecución manual registrada: respondió `PONG` usando la sesión guardada del host; `JUNIE_API_KEY` inválida fue rechazada por autenticación. La prueba nueva verifica precedencia local, no una API key válida. | passed_with_limit |
| Claude CLI con prompt por stdin | El CLI aceptó la entrada y devolvió su sobre JSON, pero no completó respuesta porque no había sesión de login. | blocked_auth |
| mcode CLI | No instalado en el host; verificación runtime no disponible. Tests y suite completa sí pasaron. | not_run |
| `pandorx pdd pr-size --base origin/develop --head HEAD` | merge-base `c2cadfa1664a89a399a291385326d5399d08289d`; +232 -38 = 270/600 líneas. | passed |

Las pruebas unitarias con fakes cubren argumentos, stdin, cwd y entorno. La ausencia de login de Claude y de binario mcode se conserva como limitación; no se afirma una respuesta real de esos dos proveedores.

## 9. Memoria y decisión

- Consulta inicial: `pandorx memory search "provider CLI stdin workspace directory argv secrets opencode job execution"`; no se recuperó una decisión específica de este cambio. Los resultados de IPC/Jobs eran ajenos al alcance.
- No se registra una decisión de arquitectura nueva: el cambio conserva contratos de ProviderRequest y de sesión.
