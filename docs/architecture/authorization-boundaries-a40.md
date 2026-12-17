# Fronteras y políticas de autorización (A40.1)

Base observada: `develop` en `98f4c98` (2026-12-17).

Épica relacionada: [#74 — A40 Políticas y autorización](https://github.com/yan2005dris-afk/pandorx-harness/issues/74).

Documentos previos que esta auditoría enlaza y no repite:

- [runtime-characterization-v1.md](runtime-characterization-v1.md): composición de la CLI y ausencia de un servidor MCP propio.
- [local-ipc-auth-transport-a27-proposal.md](local-ipc-auth-transport-a27-proposal.md) y [ADR 0032](../decisions/0032-local-ipc-account-trust-boundary.md): límite de confianza de la cuenta del sistema para IPC.
- [runtime-startup-ownership-a31.md](runtime-startup-ownership-a31.md): propietarios de procesos y cierres del runtime.
- [ADR 0015](../decisions/0015-delegation-mcp-server-and-global-catalog.md): delegación, catálogo global y allowlist de herramientas.

Esta auditoría describe el código visible en la base indicada. Los tests se citan como evidencia de que existe una aserción en el repositorio; no se ejecutaron en este trabajo read-only.

## Resumen

- El límite de seguridad efectivo es la **cuenta del sistema operativo** (ADR 0032). Las comprobaciones de la aplicación son guardarraíles de coherencia: no aíslan dos procesos de la misma cuenta.
- No hay servidor MCP propio en este árbol. `pandorx mcp` fue retirado y un test impide reintroducirlo (`cmd/pandorx/capability_cmd_test.go:151-157`; `docs/architecture/runtime-characterization-v1.md:44,103,111`). La superficie MCP restante es configuración/materialización de servidores externos y un health probe que ejecuta el comando declarado en el catálogo.
- La guarda de rol delegado `requireParentOrchestrator` se aplica **por comando**, no por caso de uso. Hay entradas al mismo caso de uso protegidas y no protegidas.
- La política de delegación se lee de dos ámbitos. La política de proyecto vive en el workspace y puede autorizar por sí sola cuando la de máquina no existe.
- La autorización del worker descansa en el **lease** (`claimed_by` + `lease_generation` + expiración + attempt), no en una identidad de proceso.
- Las **escrituras de política** (delegación, native-overflow, catálogo de capacidades, credenciales) no tienen guarda; las acciones que esas políticas habilitan, sí.

## Modelo por capas

| Capa | Mecanismo | Evidencia | Efecto |
|---|---|---|---|
| Cuenta del SO | Permisos de archivo, UID/SID del peer, DACL | ADR 0032; `cmd/pandorx/job_unix_endpoint.go:51-70,140-160,227-239`; `cmd/pandorx/job_windows_endpoint.go:86-170` | Frontera real entre usuarios. No separa aplicaciones de la misma cuenta. |
| Rol delegado | Variable de entorno `PANDORX_DELEGATED_ROLE` | `cmd/pandorx/delegated_guard.go:10-14`; `internal/orchestration/app/run_flow/delegated_context.go:5-6`; `internal/orchestration/adapters/providers/cliexec/cliexec.go:128-133` | Evita que un agente hoja cree trabajo por accidente. No es identidad verificable. |
| Política de delegación | `delegation.json` de máquina y proyecto, fusión con veto | `internal/governance/domain/delegation.go:59-82`; `internal/governance/adapters/fs/delegation_policy_store_fs.go:55-128`; `internal/orchestration/adapters/cli/delegation_composition.go:89-98,159` | Decide si la delegación puede ejecutar código. Se comprueba en varios puntos. |
| Lease de Job | CAS SQL por owner, generación, expiración y attempt | `internal/project/domain/delegate_job_transition.go:8-63`; `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:681-700,715-730,1514-1528` | Impide que dos workers escriban el mismo Job. |
| Estado del Job | Transiciones por actor declarado | `internal/project/domain/delegate_job_transition.go:27-63`; `internal/project/adapters/sqlite/delegate_child_decisions.go:14-55` | Ordena el ciclo de vida; no identifica al llamante. |
| Allowlist de herramientas | Se materializa en la línea de comandos de un servidor MCP externo | `internal/governance/domain/capability.go:137-139`; `internal/orchestration/adapters/providers/claude/materializer.go:66-70`; ADR 0015:178-184 | No se aplica dentro de este árbol. |

## Mapa entrada → comprobación → política

### Delegación y CLI

| Entrada | Comprobación | Política | Evidencia |
|---|---|---|---|
| `pandorx delegate` | Guarda de rol delegado; política de delegación; rol del catálogo; reviewer obligatorio y distinto del worker | Un rol delegado no delega; sin autorización no se ejecuta; el trabajo no se revisa a sí mismo | `delegate_cmd.go:55`; `service.go:419-424`; `service.go:1005-1016` |
| `pandorx delegate` (respuesta / reanudación) | Política de delegación; estado del checkpoint; el flujo del lineage debe coincidir con el rol | Mismas reglas en las tres entradas del servicio | `service.go:200-205,684-718` |
| `pandorx pdd next --role` | Política de delegación | Solo reclama trabajo si la delegación está autorizada | `pdd_items.go:51-63` |
| `pandorx worker` | Guarda de rol delegado; re-chequeo de política por Job | Un worker no hereda el rol de un agente; cada Job se autoriza al ejecutar | `worker_cmd.go:51,411-422` |
| `pandorx delegation allow\|deny` | Ninguna | Escribe la política que habilita o veta la delegación | `delegation_cmd.go:45-48,75-127` |
| `pandorx delegation native-overflow allow\|revoke` | Ninguna | Escribe la política de overflow nativo | `native_overflow_cmd.go:22-44` |
| `pandorx capability …` (incl. `--global`) | Ninguna; `--global` y `--db` son mutuamente excluyentes | El catálogo decide roles, skills y servidores MCP que se materializan | `capability_cmd.go:372-410` |

### Jobs

| Entrada | Comprobación | Política | Evidencia |
|---|---|---|---|
| `pandorx job answer` | Guarda; estado `needs_input`; opciones válidas; no responder propuestas de hijos | Solo responde un checkpoint humano respondable | `job_answer.go:38,67-90` |
| `pandorx job children` | Guarda; batch exacto; decisión sellada una vez; resultados terminales | El padre autoriza un batch concreto | `job_children.go:24,53-57,60-116` |
| `pandorx job cancel <id>` | Ninguna (decisión documentada) | La CLI individual opera por estado; el radio es un Job | `job_cancel.go:40-101`; `pdd/progress/controlled-job-cancellation-j09.md:116-117` |
| `pandorx job cancel --group` | Guarda | Mayor radio: exige el mismo guard que `job children` | `job_cancel.go:30-39`; J09:351-353 |
| `pandorx job watch` (respuesta interactiva) | Guarda solo si va a responder | Leer estado no requiere guarda; responder sí | `job_cmd.go:217` |
| `pandorx job pr-published` | Ninguna; el enqueue solo ocurre si el grupo autorizó revisión de PR | Registra el evento y puede encolar un reviewer | `job_pr_published.go:52-78,103-150` |
| `pandorx job events\|wait\|status` | Ninguna | Lectura de estado y eventos durables | `job_events.go`; `job_group_wait.go`; `job_cmd.go:49-180` |

### IPC

| Entrada | Comprobación | Política | Evidencia |
|---|---|---|---|
| `pandorx job stdio` | Guarda al arrancar; workspace y DB fijados por sesión; una suscripción; answer validado | El host confía en los pipes heredados; cada conexión puede suscribirse a un Job del workspace y responder su checkpoint | `job_stdio.go:118,124-133,249-352`; `job_answer.go:67-90`; `docs/architecture/job-subscription-stdio-v1.md` |
| `pandorx job broker` (Unix / Windows) | Guarda; directorio 0700 y socket 0600; UID del peer / DACL del usuario | La cuenta del SO es el límite; no hay autorización por Job más allá de la suscripción | `job_unix_broker.go:32`; `job_unix_endpoint.go:51-70,140-160,227-239`; `job_windows_broker.go:28`; `job_windows_endpoint.go:86-170` |

### Revisión y checkpoints

| Entrada | Comprobación | Política | Evidencia |
|---|---|---|---|
| `pandorx review approve\|reject\|request-changes` | Guarda; lineage en `awaiting_review_approval`; flujo `delegate:<rol>` coincide | Solo el orquestador padre (o humano) decide la revisión | `review_approval_cmd.go:73,77`; `service.go:704-718` |
| `pandorx review rerun` / `pandorx lineage review` | Ninguna; reabre el lineage y lo vuelve a sellar como aprobado o escalado | Cualquier llamante puede re-ejecutar las lentes; `--provider` elige cualquier provider revisable | `consolidate.go:51-52`; `cli_lineage.go:138-235,236-296`; `review_lineage.go:173,267-291`; `lineage.go:485-492` |
| `pandorx run --plan-decision` | Ninguna; solo revisión de plan vigente | Cualquier llamante puede aprobar, rechazar o pedir cambios de un plan pendiente | `cli_run.go:132,198`; `service.go:696-701,1431-1457` |
| `/planner approve\|changes\|reject` (TUI) | Ninguna | Es la interfaz del humano en su propia sesión | `chat_commands.go:133-190` |

### Worker y persistencia del proyecto

| Entrada | Comprobación | Política | Evidencia |
|---|---|---|---|
| Claim, heartbeat, complete, fail, confirmar cancelación | CAS por `claimed_by`, `lease_generation`, expiración y attempt | Solo el owner vigente escribe el Job | `delegate_job_repository_sqlite.go:321-425,681-700,715-730,1514-1528`; `worker_cmd.go:587` |
| Resolución administrativa de Job suspendido | CAS por estado esperado; sin identidad de llamante | Cierra `needs_input` / `awaiting_review_approval` | `delegate_job_repository_sqlite.go:1140-1172`; `service.go:900-911` |
| Propuesta y decisión de hijos | CAS por batch, pregunta y estado; una sola decisión | El batch propuesto es el único autorizable | `delegate_child_decisions.go:14-55`; `job_children.go:53-57` |
| Cancelación de grupo | CAS por miembro; pausados no se tocan | Terminales no se reescriben | `delegate_job_group_repository_sqlite.go:113-220` |
| Claim de handoff | Unicidad SQL por ticket dependiente | Un solo handoff por ticket | `handoff_sqlite.go:14-40` |
| Memoria de proyecto | Ciclo de vida por estado; `human_confirmed` exige TTY y confirmación exacta | La procedencia humana no se puede declarar por JSON | `internal/project/app/knowledge/lifecycle.go:52-110`; `record_cmd.go:171-231` |

### Gobierno y hooks

| Entrada | Comprobación | Política | Evidencia |
|---|---|---|---|
| `pandorx hook-guard pre-push\|commit-msg\|pre-tool` | Rama protegida, sincronía, CI, `Risk:`, denylist | Guardarraíl de Git/agente, no de Pandorx en ejecución | `internal/governance/app/apply_hooks/guard.go:20-95,156-177`; `hook_guard.go:42-114` |
| `pandorx install-hooks` | Ninguna | Instala hooks de Git y manifiestos de agentes | `install_hooks.go:14-105`; `templates.go:19-178` |
| PreToolUse de agentes externos | Coincidencia de patrón; acción `prompt` | Pide confirmación, no deniega | `templates.go:106-140,144-178` |

## Bypass posibles

- **B1. La guarda de rol es cooperativa.** `requireParentOrchestrator` solo lee `PANDORX_DELEGATED_ROLE`. Un shell delegado puede ejecutar `env -u PANDORX_DELEGATED_ROLE pandorx worker` o `PANDORX_DELEGATED_ROLE= pandorx delegate …`. No hay identidad del kernel detrás. La prueba existente verifica el rechazo normal, no la resistencia a la manipulación (`delegated_guard_test.go:10-26`).
- **B2. Cobertura desigual por caso de uso.** Decidir una revisión tiene una entrada protegida y otra no (`review approve` frente a `review rerun`); aprobar un plan no tiene guarda (`pandorx run --plan-decision`); escribir la política no tiene guarda mientras usarla sí.
- **B3. La política de proyecto puede autorizar.** `<workspace>/.pandorx/delegation.json` se lee del workspace y una autorización de proyecto basta si no hay política de máquina (`delegation.go:69-82`; test explícito en `delegation_test.go:28-30`). Si el repositorio versiona ese archivo, el repositorio autoriza la delegación en la máquina.
- **B4. Identidad de workspace/DB controlada por entorno o repositorio.** `PANDORX_DB` anula la ruta (`cli_run.go:752-762`; `worker_cmd.go:846-874`; `delegate_cmd.go:215-224`); `PANDORX_WORKSPACE` elige workspace (`workspace.go:51-98`); `.pandorx/config.json` puede declarar `project_name` y redirigir a la base de otro proyecto (`paths.go:87-113,148-163`). No todas las entradas resuelven igual: `workerWorkspace` no evalúa symlinks ni rechaza `/` (`worker_cmd.go:187-207`) mientras `ResolveWorkspace` sí rechaza la raíz (`workspace.go:127-131`); `pandorx run` y `pandorx review` usan `os.Getwd()` e ignoran `PANDORX_WORKSPACE` (`cli_run.go:123`; `review_approval_cmd.go:77`).
- **B5. Checkpoint de revisión eludible o repetible.** `--auto-review` / `--require-review-approval=false` omite la pausa humana sin tope de política (`delegate_cmd.go:105-107,131-132`; `service.go:536-539`). `review rerun` reabre un lineage ya sellado y permite repetir lentes hasta un veredicto limpio (`review_lineage.go:173,267-291`). La aprobación no comprueba que el llamante sea el humano dueño del Job.
- **B6. Allowlist de herramientas sin aplicación en este árbol.** Solo se pasa al comando del servidor MCP externo (`materializer.go:66-70`; `opencode/materializer.go:250-260`). `Config.ToolAllowlist` no tiene lector de producción (`internal/orchestration/adapters/delegation/config.go:130-135`). El comentario de `roles.go` dice que la allowlist queda vacía, pero implementer y reviewer declaran entradas (`roles.go:24-26` frente a `55-58,82-85`). ADR 0015:178-184 reconoce que nada la aplica y que la semántica del vacío no está decidida.
- **B7. Hooks como denylist duplicada y divergente.** El guard de Go deniega (`guard.go:156-177`); los manifiestos de agentes piden confirmación (`templates.go:106-140,144-178`) con los mismos patrones copiados. Un hook instalado se salta con `git push --no-verify` o no instalándolo.
- **B8. Gates de alcance condicionales.** El scope gate se omite si no hay `WorkspaceDir`, salida de plan o Sección 7 (`service.go:108-121`), y en delegación solo aplica si hay `PDDGatePolicy` derivada de un ticket (`run_delegated.go:196-208`; `service.go:1024-1063`). `.pandorx/`, `pdd/active/`, `pdd/archive/` y `pdd/tasks/` están excluidos del alcance (`scope_gate.go:101-110`). El motor de gates AST/diff de governance no tiene consumidor de producción en este árbol (`internal/governance/app/gates/doc.go`).
- **B9. Identidad de fallback nativo por entorno.** `native-fallback begin` exige `CODEX_THREAD_ID`, pero `Depth` es autodeclarado (documentado en `pdd/review/audit-nested-delegation-a17.md:56`). `finish` y `status` no tienen guarda, y el cierre de overflow acepta la sesión declarada cuando lleva prefijo `overflow:` (`native_fallback_cmd.go:58-66`).
- **B10. IPC sin autorización por Job.** Una conexión autenticada por cuenta puede suscribirse a cualquier Job del workspace fijo y responder su checkpoint; STDIO no tiene identidad propia (`job_stdio.go:249-352`; `job_subscription_broker.go:111`). ADR 0032 lo acepta; la política de `jobs/answer` sigue listada como decisión pendiente en la propuesta A27.
- **B11. Catálogo global abierto en lectura/escritura.** La delegación abre el catálogo global con el mismo `BoltSink` escribible que la CLI (`global_catalog.go:50-66,88-95`) aunque ADR 0015:201-202 dice que el servidor mantiene un handle de solo lectura. No hay un modo read-only en el adaptador.

## Políticas duplicadas o inconsistentes

- **D1. Autorización de delegación en cuatro puntos:** servicio de delegación (inicio, respuesta, reanudación), ejecución del worker, reclamo `pdd next` y `native-fallback begin` (`service.go:200,419,684`; `worker_cmd.go:411`; `pdd_items.go:57`; `native_fallback_cmd.go:68-81`). Es defensa en profundidad intencional, pero no hay un único choke point y cada entrada debe recordar llamarla.
- **D2. Decisión de revisión en dos motores y tres entradas:** `resumeDelegatedReview` (`service.go:662-895`) y `ReviewLineage` (`review_lineage.go:148-300`), con `review approve`, `review rerun` y `lineage review`.
- **D3. Denylist de comandos peligrosos en tres copias:** `guard.go:20-28`, `templates.go:112-120` y `templates.go:150-158`, con decisión distinta (`deny` frente a `prompt`).
- **D4. Guard de pre-push en dos implementaciones:** el hook shell (`templates.go:19-89`) y `pandorx hook-guard pre-push` (`guard.go:30-77`). El shell ejecuta tests/vet; el de Go añade PDD doctor.
- **D5. Scope gate en tres rutas:** `verifyScopeGate` (`service.go:108-135`), `verifyWorkspaceScopeGate` (`service.go:123-135` usada por `run_delegated.go:204`) y el alcance de planificación (`planning_scope.go`). Todas comparten `gates.VerifyFileBoundaries` (`scope_gate.go:122-151`).
- **D6. Resolución de workspace en cuatro variantes:** `ResolveWorkspace` (`workspace.go:65-98`), `workerWorkspace` (`worker_cmd.go:187-207`), `os.Getwd()` en `run`/`review` (`cli_run.go:123`; `review_approval_cmd.go:77`) y `resolveJobWorkspace` (`job_cmd.go:41-47`).
- **D7. Resolución de la DB en cuatro variantes:** `defaultDBPath` (`cli_run.go:752-762`), `resolveDBPath` (`cli_workspace.go:21-36`), `delegateDBPath` (`delegate_cmd.go:215-224`) y `workerDBPath`/`effectiveWorkerDBPath` (`worker_cmd.go:846-874`). No todas normalizan la ruta del override.
- **D8. Allowlist semánticamente indefinida:** comentario vacío, datos no vacíos, materialización al servidor externo y ninguna aplicación local (`roles.go:24-26,55-58,82-85`; ADR 0015:178-184).

## Riesgos

- **R1 (alto dentro del invariante A17, no barrera de seguridad):** un agente delegado con shell puede quitar la variable, ejecutar `worker`/`delegate`, re-sellar su propia revisión con `review rerun` o aprobar un plan pendiente. El invariante "agente hoja" depende hoy de buena conducta del entorno, no de una comprobación verificable.
- **R2 (medio):** la política de proyecto versionada en un repositorio puede autorizar delegación o ampliar el catálogo de roles; la procedencia del archivo no se comprueba.
- **R3 (medio):** la divergencia de workspace/DB entre comandos puede hacer que una decisión se escriba en una base y se lea en otra, o que se aplique la política de otro proyecto.
- **R4 (medio):** el checkpoint humano de revisión se omite con un flag y se puede repetir la revisión; no hay una decisión de máquina que lo impida.
- **R5 (medio):** la allowlist de herramientas se declara pero no se aplica en este árbol; la garantía real depende de un servidor MCP externo no verificable aquí.
- **R6 (bajo-medio):** los gates de alcance no aplican sin ticket o sin Sección 7, y el motor de gates de governance está sin conectar.
- **R7 (bajo):** los hooks son guardarraíles denylist, duplicados y esquivables; no deben presentarse como control de seguridad.

## Unidades siguientes

- **A40.2 — Centralizar una comprobación de autorización compartida: confirmada.** La evidencia muestra el mismo caso de uso con entradas protegidas y no protegidas (revisión, plan, política). La unidad puede definir una comprobación compartida en el borde del caso de uso, con las mismas reglas para todas las entradas y sin cambiar permisos ya aprobados. No debe crear un motor de políticas nuevo: el estado ya tiene actores de transición, lease y política de delegación.
- **A39.2 — Plantilla versionada de un flujo existente: depende y sigue siendo válida.** Debe preservar que la aprobación obligatoria no se omite; este mapa es la referencia de qué checkpoints existen y cuáles son condicionales.
- **A36.3 — Autorizar e iniciar un ExecutionRun: depende y sigue siendo válida.** Debe consumir la comprobación de A40.2 y distinguir aceptación de transición confirmada, como ya hace el lease del Job.
- **A46.2 — Contratos de mutación de checkpoint y revisión: depende y sigue siendo válida.** El mapa de las entradas `job answer`, `job children`, `review approve`, `review rerun` y `run --plan-decision` es la base de sus fixtures de autorización y de versión obsoleta.

Ninguna unidad de la épica se descarta en esta auditoría.

## Límites

- Auditoría de código y documentos; no se ejecutaron tests ni procesos.
- El servidor MCP "pandorx" que los materializadores referencian no está en este repositorio; no se puede verificar su aplicación de la allowlist desde este árbol.
- No se midió comportamiento entre plataformas; las conclusiones de Windows se basan en la lectura de su endpoint.
- La frontera de cuenta del SO hace que muchas de estas comprobaciones sean de coherencia y no de aislamiento; la severidad se expresa respecto del invariante declarado, no de una frontera de usuario.

## A40.2: la comprobación compartida

Decisiones del humano ya aplicadas sobre este mapa:

- `requireParentOrchestrator` es un **guardarraíl de coherencia**, no una frontera de seguridad. Su implementación vive en `run_flow.RequireParentOrchestrator` y la usan igual la CLI y los adaptadores que poseen comandos (`review rerun`, `run --plan-decision`).
- La política de proyecto **no autoriza** la delegación por sí sola: solo restringe sobre la política de máquina (`EffectiveDelegation`). Un `.pandorx/delegation.json` versionado ya no puede autorizar la máquina (cierra B3/R2).
- La comprobación cubre las entradas antes no protegidas del mismo caso de uso: `review rerun`/`lineage review`, `run --plan-decision`, `delegation allow|deny` y `delegation native-overflow allow|revoke`; `job pr-published` recibe la guarda de `job children`.
- `--auto-review` / `--require-review-approval=false` exige una decisión explícita de máquina (`delegation allow --global --auto-review`). Una política de proyecto no la concede.
- Queda fuera la unificación de resolución de workspace/DB (unidad aparte; B4, D6, D7).
- La allowlist de herramientas sigue dividida entre el harness que la declara y el servidor MCP externo que la aplica (B6, D8); no se cambia aquí.
