# Plan: [A40] Políticas y autorización: auditoría y comprobación compartida

Status: progress

## 1. Descripción y alcance

Auditar en la base actual de `develop` (`98f4c98`, 2026-12-17) las políticas y fronteras de autorización existentes de Pandorx: CLI, superficie MCP, worker, revisión/checkpoints, `internal/governance`, la guarda `requireParentOrchestrator` y las comprobaciones repartidas por `internal/project`. Producir un mapa entrada → comprobación → política con archivo:línea, enumerar bypass posibles y señalar políticas duplicadas o inconsistentes. No modificar código de producción, no proponer implementación y no cerrar issues relacionadas.

La segunda unidad, A40.2 (#74), implementa la comprobación compartida que la auditoría confirmó: las entradas al mismo caso de uso que hoy no pasan por ninguna guarda pasan por la misma que sus entradas hermanas, sin cambiar permisos ya aprobados. La unidad no crea un motor de políticas: reutiliza la guarda de rol existente y la política de delegación de máquina/proyecto.

Tamaño estimado: M (documental + cambios acotados).
Estrategia de entrega: un PR documental a `develop` (A40.1, `ec79180`) y un segundo PR acotado con la comprobación compartida (A40.2), máximo 600 líneas frente a su base inmediata cada uno.

## 2. Dependencias previas

- Épica A40 #74; unidad candidata A40.1.
- A01 #27 y A03 #29, indicadas por la issue como dependencias.
- A24 #50: protocolo versionado de suscripción de Jobs, consumido por A40.2.
- A27 #53 y ADR 0032: frontera de confianza de la cuenta del sistema para IPC local.
- A31.1: inventario de arranque/parada y propietarios del runtime, reutilizado para no duplicar el lifecycle.
- A17: límite de delegación anidada, que documentó la guarda de rol delegado.

## 3. Specs numeradas

- **S1**: Mapear entradas y comprobaciones — Identificar los puntos de autorización de la CLI (`cmd/pandorx`), la superficie MCP disponible, el worker, la revisión/checkpoints, `internal/governance` y `internal/project`. Para cada entrada registrar la comprobación aplicada, la política que la justifica y la referencia archivo:línea. Distinguir comprobaciones de identidad, de estado, de recurso y de seguridad del SO.
- **S2**: Identificar bypass posibles — Describir cómo se puede eludir cada frontera: variables de entorno heredadas y manipulables, entradas no protegidas al mismo caso de uso, política de proyecto versionable, workspace/DB controlados por entorno o configuración, checkpoints omitibles o repetibles, y límites de cuenta del SO. Diferenciar barrera de seguridad de guardarraíl.
- **S3**: Detectar políticas duplicadas o inconsistentes — Buscar la misma política implementada en varios lugares con decisiones distintas (guardas, denylists, gates de alcance, resolución de workspace/DB, allowlist de herramientas) y señalar contradicciones entre documentación, datos y código.
- **S4**: Confirmar o descartar unidades siguientes — Decidir si la auditoría confirma A40.2 y si mantiene las dependencias de A39.2, A36.3 y A46.2, con el alcance que cada una puede consumir. No proponer implementación todavía.
- **S5**: Registrar evidencia, riesgos y límites — Documentar riesgos, preguntas abiertas para el humano y límites de la auditoría; validar la estructura PDD y el tamaño del cambio.
- **S6 (A40.2)**: Clasificar y centralizar la guarda de rol — `requireParentOrchestrator` se documenta como guardarraíl de coherencia, no frontera de seguridad (la cuenta del SO es la frontera, ADR 0032). Su implementación pasa a `run_flow.RequireParentOrchestrator` para que la CLI y los adaptadores de comando usen la misma regla.
- **S7 (A40.2)**: La política de proyecto solo restringe — `EffectiveDelegation` deja de autorizar con la política de proyecto sola: el proyecto puede vetar o acotar, pero no crear la confianza de la máquina. `AutoReview` solo se honra desde la política de máquina.
- **S8 (A40.2)**: Cubrir las entradas no protegidas del mismo caso de uso — `review rerun` / `lineage review`, `run --plan-decision`, `delegation allow|deny`, `delegation native-overflow allow|revoke` y `job pr-published` pasan por la guarda compartida. Los flujos legítimos de hoy (humano u orquestador padre) siguen funcionando.
- **S9 (A40.2)**: Checkpoint de revisión con decisión de máquina — `--auto-review` / `--require-review-approval=false` solo omite la pausa humana si la política de máquina lo autorizó explícitamente (`delegation allow --global --auto-review`); una política de proyecto no puede levantarlo.
- **S10 (A40.2)**: Evidencia y límites — Probar que cada entrada protegida y no protegida rechaza igual una acción no autorizada; dejar fuera la unificación de resolución de workspace/DB (unidad aparte) y documentar la allowlist con la división harness / servidor MCP externo sin cambiarla.

## 4. Contrato de entrada

Issue épica #74 con la unidad A40.1 y su criterio; base `origin/develop` en `98f4c98`; worktree `authorization-boundaries-audit-a40` en la rama `feat/audit-authorization-boundaries-a40`; documentos previos de arquitectura y ADR disponibles en el árbol.

## 5. Contrato de salida

- `docs/architecture/authorization-boundaries-a40.md`: mapa de autorización, bypass, duplicaciones, riesgos, unidades siguientes y las decisiones de A40.2.
- `pdd/progress/authorization-boundaries-audit-a40.md`: este plan con evidencia.
- `pdd/tasks/authorization-boundaries-audit-a40.md`: ticket de la unidad.
- A40.2 añade la comprobación compartida en `run_flow`, las guardas de las entradas listadas en S8 y la autorización explícita de `--auto-review`; sin cambios de esquema, de issues ni de PR.

## 6. Seguridad y resiliencia

Auditoría read-only de código, documentos y tests existentes. No se ejecutan workers ni providers, no se abren bases reales del usuario y no se manipulan procesos ni se crean fixtures persistentes. No se requieren pruebas destructivas.

- Destructive Testing Plan:
  No destructive tests. Read-only inspection only; do not access the user's SQLite databases, launch runtime processes, or create persistent resources.

## 7. Archivos afectados

A40.1:

- `docs/architecture/authorization-boundaries-a40.md`
- `pdd/progress/authorization-boundaries-audit-a40.md`
- `pdd/tasks/authorization-boundaries-audit-a40.md`

A40.2:

- `internal/orchestration/app/run_flow/delegated_context.go` (comprobación compartida)
- `cmd/pandorx/delegated_guard.go`, `cmd/pandorx/auto_review_guard.go`
- `cmd/pandorx/delegation_cmd.go`, `cmd/pandorx/native_overflow_cmd.go`, `cmd/pandorx/job_pr_published.go`, `cmd/pandorx/delegate_cmd.go`
- `internal/orchestration/adapters/cli/cli_lineage.go`, `internal/orchestration/adapters/cli/cli_run.go`
- `internal/governance/domain/delegation.go` y sus pruebas
- `cmd/pandorx/authorization_boundaries_test.go` y pruebas ajustadas a la nueva semántica

## 8. Evidencia y decisión

La auditoría completa está en `docs/architecture/authorization-boundaries-a40.md`. Resumen por spec:

- **S1:** Se mapearon las superficies con 11 llamadas a `requireParentOrchestrator` en 10 comandos (el broker tiene una por plataforma) más su definición, la política de delegación (máquina/proyecto), el lease del Job, las transiciones por actor, las decisiones de hijos, la cancelación de grupo, los checkpoints de revisión/plan, los transports STDIO/broker y los guards de hooks. No existe servidor MCP propio en este árbol; `pandorx mcp` fue retirado y está cubierto por `TestPandorxDoesNotShipAnMCPCommand`.
- **S2:** Se documentaron once bypass posibles, entre ellos la guarda de rol basada en variable de entorno, la cobertura desigual por caso de uso, la política de proyecto que puede autorizar sola, la resolución divergente de workspace/DB, la revisión repetible (`review rerun`), la allowlist de herramientas sin aplicación local y la autorización IPC limitada a la cuenta del SO.
- **S3:** Se detectaron ocho políticas duplicadas o inconsistentes: autorización de delegación en cuatro puntos, dos motores de decisión de revisión, denylist de comandos en tres copias con decisión distinta, guard de pre-push duplicado, scope gate en tres rutas, cuatro resoluciones de workspace y cuatro de DB, y la allowlist semánticamente indefinida.
- **S4:** A40.2 queda confirmada por la inconsistencia entre entradas del mismo caso de uso. A39.2, A36.3 y A46.2 siguen siendo válidas como consumidoras del mapa; ninguna unidad de la épica se descarta.
- **S5:** Los riesgos y preguntas abiertas están en el informe de arquitectura; los límites se listan abajo.

Comandos ejecutados (cada fila es una ejecución independiente):

| Specs | Required | State | Exact command | Exit/result and observed output | Output link |
|---|---|---:|---|---|---|
| S1 | yes | passed | `gh issue view 74` | 0; unidades A40.1/A40.2 y criterio de la unidad. | Issue #74 |
| S1-S2 | yes | passed | `grep -rn "requireParentOrchestrator" cmd/pandorx --include='*.go' \| grep -v _test` | 0; 12 líneas: 11 llamadas en 10 comandos y la definición en `delegated_guard.go:10`. | Inline en el informe |
| S1-S2 | yes | passed | `grep -rn "DelegationAllowed" --include='*.go' internal cmd \| grep -v _test` | 0; interfaz en `adapters/delegation/config.go:22`, puerto en `delegate/ports.go:32`, implementación en `delegation_policy_store_fs.go:109`, chequeo en `delegate/service.go:1452`, usos en `pdd_items.go:57`, `native_fallback_cmd.go:74` y `worker_cmd.go:413`. | Inline en el informe |
| S1-S2 | yes | passed | `grep -rn "PANDORX_DELEGATED_ROLE" --include='*.go' . \| grep -v _test` | 0; una constante en `run_flow/delegated_context.go:6`; el productor usa la constante desde `cliexec.go:128-133`. | Inline en el informe |
| S3 | yes | passed | Lectura directa de `delegation.go`, `delegate_job_transition.go`, `delegate_child_decisions.go`, `delegate_job_group_repository_sqlite.go`, `scope_gate.go`, `apply_hooks/*.go`, `job_stdio.go`, `job_unix_endpoint.go`, `job_windows_endpoint.go`, `review_lineage.go`, `cli_lineage.go` | 0; base del mapa, bypass y duplicaciones. | Rutas citadas en el informe |
| S4 | yes | passed | `gh issue view 73 --json number,title -q '"\(.number) \(.title)"'`; mismo comando para 70 y 80 | 0; títulos de A39, A36 y A46; sus cuerpos declaran las dependencias A40.1 (A39.2, A46.2) y A40.2 (A36.3). | Issues #73, #70, #80 |
| S5 | yes | passed | `go build -o /tmp/opencode/pandorx-a40 ./cmd/pandorx` | 0; binario construido sin errores. | `/tmp/opencode/pandorx-a40` |
| S5 | yes | passed | `pandorx pdd validate plan pdd/progress/authorization-boundaries-audit-a40.md` | 0; el plan satisface la estructura PDD canónica de 7 secciones. | Inline |
| S5 | no | failed (pre-existing) | `/tmp/opencode/pandorx-a40 pdd doctor` | 3 findings R4 en `pdd/progress/{controlled-job-cancellation-j09,events-questions-mock-u05,multiprovider-job-scheduling-j10}.md` (Status no canónico); ninguno pertenece a esta unidad. | Inline |
| S1-S4 | no | not_run | `go test ./...` | No ejecutado: auditoría read-only sin cambios de producción. Los tests citados son referencias de fuente, no ejecuciones. | N/A |

La auditoría no crea un motor de políticas ni cambia permisos. Las severidades del informe se expresan respecto del invariante declarado (agente hoja, checkpoint humano), no de una frontera entre usuarios.

### Evidencia de A40.2

Decisiones aplicadas (elegidas por el humano): guarda de rol como guardarraíl de coherencia; política de proyecto solo restrictiva; comprobación compartida para `review rerun`/`lineage review`, `run --plan-decision` y las escrituras `delegation allow|deny` y `native-overflow allow|revoke`; `--auto-review` con decisión explícita de máquina; `job pr-published` con la guarda de `job children`. Fuera de la unidad: unificación de resolución workspace/DB y aplicación local de la allowlist (se documenta la división harness / servidor MCP externo).

| Specs | Required | State | Exact command | Exit/result and observed output | Output link |
|---|---|---:|---|---|---|
| S6-S10 | yes | passed | `go build ./...` | 0; todo el árbol compila. | Inline |
| S6-S10 | yes | passed | `go vet ./...` | 0; sin hallazgos en todo el árbol. | Inline |
| S7-S10 | yes | passed | `go test ./internal/governance/...` | 0; `adapters/fs`, `adapters/mcp`, `adapters/sqlite`, `app/*` y `domain` ok. | Inline |
| S8-S10 | yes | passed | `go test ./internal/orchestration/adapters/cli/` | 0; la composición y la resolución de workspace pasan con la nueva semántica. | Inline |
| S8 | yes | passed | `go test ./cmd/pandorx/` | 0; 116 s, toda la CLI pasa, incluidas `authorization_boundaries_test.go` y las pruebas ajustadas a máquina. | Inline |
| S6-S10 | yes | passed | `go test -race ./cmd/pandorx/` | 0; 184 s, sin avisos de data race. Una ejecución combinada anterior falló de forma intermitente en `cmd/pandorx`; la repetición aislada pasó. | `/tmp/opencode/race-cmd.log` |
| S6-S10 | yes | passed | `go test -race ./internal/governance/... ./internal/orchestration/adapters/cli ./internal/orchestration/app/run_flow ./internal/orchestration/app/delegate` | 0 en los paquetes tocados; sin avisos de data race. `TestStdioHealth/valid` falla bajo `-race` en `adapters/mcp` (paquete no tocado) y se reprodujo igual en el HEAD base: pre-existente. | Inline |
| S10 | yes | passed | `pandorx pdd validate plan pdd/progress/authorization-boundaries-audit-a40.md` | 0; 7 secciones canónicas presentes y ordenadas. | Inline |

## 9. Revisión y memoria

A40.1 dejó preguntas que A40.2 resolvió con las decisiones del humano: la guarda de rol se clasifica como guardarraíl (no barrera), la política de proyecto solo restringe, las entradas de revisión/plan/política y `job pr-published` comparten guarda, y `--auto-review` exige decisión de máquina.

Pendientes (fuera de esta unidad, documentados para las siguientes):

- Unificación de la resolución de workspace/DB entre comandos (B4, D6, D7): unidad aparte.
- Aplicación local de la allowlist de herramientas: el harness la declara y el servidor MCP externo la aplica (B6, D8); sin cambio aquí.
- A39.2, A36.3 y A46.2 consumen este mapa; A36.3 debe usar la comprobación compartida al autorizar un ExecutionRun.
- Repetición de lentes (`review rerun`) sigue permitida al orquestador padre: la guarda cierra la entrada delegada, no cambia el permiso aprobado del humano.
