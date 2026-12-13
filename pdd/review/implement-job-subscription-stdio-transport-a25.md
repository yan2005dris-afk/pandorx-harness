# Plan: Transporte STDIO bidireccional para suscripción de Jobs (A25)

Status: review

## 1. Descripción y alcance
Transporte STDIO bidireccional para suscripción de Jobs (A25)

Tamaño estimado: L (~850 líneas incluyendo PDD y pruebas).
Estrategia de entrega: dos PRs apilados, cada uno por debajo de 600 líneas y con objetivo <=400. WU1/PR1 implementa framing JSON-RPC/NDJSON, suscripción durable, EOF/cierre, privacidad y aislamiento stdout/stderr, con base vigente `origin/develop` (`47c94f6`). WU2/PR2 se basa en PR1 y añade consulta/respuesta `needs_input` y su transición durable. No mezclar WU2 en PR1; documentar los límites y medir cada PR contra su base real.

Recomendación arquitectónica propuesta: usar JSON-RPC 2.0 para correlacionar peticiones/respuestas y enviar eventos como notificaciones, sobre un binding local NDJSON en STDIO. JSON-RPC define mensajes de aplicación independientes del transporte; la delimitación por línea es responsabilidad del binding STDIO. No implementar un servidor MCP completo: la composición CLI vigente no registra un comando MCP y A25 es un canal local específico de suscripción a Jobs.

## 2. Dependencias previas
- A24 (#50) integrado por PR #124 en commit 47c94f6836a12ee423003ab45f2b211074e45882
- docs/architecture/job-subscription-protocol-v1.md
- cmd/pandorx/job_events.go
- cmd/pandorx/job_answer.go
- cmd/pandorx/delegated_guard.go

## 3. Specs numeradas
- **S1**: STDIO y framing — Exponer un proceso local de protocolo bidireccional sobre stdin/stdout con mensajes JSON-RPC 2.0 delimitados por línea. stdout contiene solo mensajes del protocolo; diagnóstico va a stderr. Correlacionar cada respuesta con su request ID y serializar las escrituras de respuesta/notificación para evitar líneas intercaladas.
- **S2**: Suscripción de eventos — Mapear la operación subscribe y la respuesta accept/error al contrato de aplicación A24, emitir eventos durables como notificaciones ordenadas por cursor, y conservar la distinción entre petición aceptada y transición confirmada. Un cliente puede solicitar cierre explícito de la suscripción; EOF finaliza solo la conexión.
- **S3**: Respuesta de checkpoint — Mientras hay una suscripción abierta, permitir consultar el checkpoint actual y aceptar una petición explícita para responder a un checkpoint `needs_input`; correlacionar respuestas RPC y reutilizar las validaciones y mutación atómica existentes. La pregunta/opciones son una vista del estado actual, nunca contenido histórico del evento durable. El evento durable posterior confirma la transición. No hacer que desconectar, cerrar la suscripción o terminar el proceso cancele el Job; cancelación queda como operación separada.
- **S4**: Resiliencia y privacidad — Rechazar entradas malformadas, versiones/cursors inválidos y respuestas en estados no respondibles sin mezclar errores de protocolo con eventos. No filtrar task/output/error/logs/spans en eventos. Limitar tamaño de frame y manejo de EOF según caracterización; cualquier pregunta se consulta como estado actual y no se adjunta al evento durable.
- **S5**: Prueba de integración local — Con proceso y cliente locales, demostrar que el cliente envía la petición/respuesta de checkpoint mientras recibe notificaciones, que stdout es parseable exclusivamente como protocolo, que stderr contiene diagnósticos separados, y que desconexión no cancela el Job. Usar SQLite y datos sintéticos dentro de t.TempDir.

## 4. Contrato de entrada
Protocolo de aplicación A24 (versión pandorx.job-subscription/1), feed durable de eventos, semántica existente de job events y answer needs_input, guard de delegación y composición CLI vigente.

## 5. Contrato de salida
Un subcomando local `pandorx job stdio` (nombre propuesto; confirmar con convenciones durante la caracterización) con framing bidireccional JSON-RPC/NDJSON, eventos durables como notificaciones, consulta del checkpoint actual y petición explícita de respuesta a checkpoint `needs_input`. El binding documentará cómo el `id` JSON-RPC se correlaciona con la petición A24 y cómo su versión/evento se representa en `params`; la respuesta a una operación y el evento durable posterior conservan significados distintos.

La consulta de checkpoint devuelve pregunta/opciones solo desde el estado actual cuando el Job sigue en `needs_input`; nunca las agrega al evento persistido. La operación de respuesta usa la validación/escritura existente. El alcance no introduce una operación de cancelación ni permite que EOF cierre/cancele el Job.

## 6. Seguridad y resiliencia
STDIO limita el transporte al proceso hijo y su cliente local; no crea un listener de red ni un daemon. Reutilizar la semántica existente para responder checkpoints, exigir estado needs_input y proteger el guard de roles delegados. stdout queda reservado al protocolo. Desconectar cierra suscripciones pero no muta Jobs; cancelación requiere una operación independiente. Eventos durables nunca contienen contenido privado de ejecución.
- Destructive Testing Plan:
  Las pruebas de proceso, SQLite, respuesta y desconexión usan exclusivamente workspace, DB y Jobs sintéticos en t.TempDir; nunca abrir ni modificar la base real del usuario.

## 7. Archivos afectados
- `cmd/pandorx/job_cmd.go` (registrar el subcomando STDIO)
- `cmd/pandorx/job_stdio.go` (dispatcher/binding JSON-RPC sobre STDIO)
- `cmd/pandorx/job_stdio_test.go` (pruebas del protocolo y proceso local)
- `cmd/pandorx/job_answer.go` (extraer y reutilizar la validación/escritura del checkpoint)
- `cmd/pandorx/delegated_guard_test.go` (verificar que un rol delegado no invoca el subcomando)
- `docs/architecture/job-subscription-stdio-v1.md` (binding entre A24 y JSON-RPC/STDIO)
- `pdd/progress/implement-job-subscription-stdio-transport-a25.md` (evidencia de implementación)

No ampliar las rutas afectadas sin aprobación. No reintroducir `pandorx mcp stdio` ni saltarse el guard `requireParentOrchestrator`.

## 8. Verificación y evidencia
- WU1/PR1 quedó en `044bc7f`; base real `origin/develop` en `47c94f6`. El proceso hijo usa SQLite y Jobs sintéticos en `t.TempDir`; la prueba verifica correlación, orden y resume exclusivo por cursor, cierre/EOF inocuos, privacidad y canales stdout/stderr.
- WU2/PR2 quedó en `f47de08`, apilado sobre PR1 `044bc7f`; implementa consulta/respuesta `needs_input`, transición durable, rechazo en estado no respondible y cobertura de robustez. No incluir estas rutas en PR1.
- Corrección de revisión manual en `b742cb0` (solo WU2): después de un `ResumeInputCheckpoint` exitoso, errores de cierre y arranque del runner quedan en stderr y no contradicen el ACK de la mutación. Si `EnsureRunner` falla, `answer_accepted` informa `job_state: queued` y `runner_status: unavailable`; se intenta el runner aun si `Close` reportó error.
- El test de regresión usa una DB y Job sintéticos en `t.TempDir`; verifica que el CAS persistió `queued`, se intentó el runner, ambos fallos post-mutación se diagnosticaron y la respuesta fue `answer_accepted`.
- Cada check tiene un único estado (`passed`, `failed`, `not_run` o `inconclusive`), specs, requisito, comando/job CI exacto, exit code/resultado, salida observada y enlace si existe. No hay artefactos de salida persistidos; se conserva el texto observado abajo.

| Check | Specs | Required | Comando / CI job | Estado | Resultado observado / salida |
|---|---|---:|---|---|---|
| Base de WU1 | S1-S5 | sí | `git merge-base HEAD origin/develop && git rev-parse origin/develop` | passed | exit 0; ambos SHA `47c94f6836a12ee423003ab45f2b211074e45882`. |
| Pruebas focalizadas WU1 con race | S1, S2, S4, S5 | sí | `go test -race ./cmd/pandorx -run 'TestJobStdio|TestDelegatedRolesCannotCreateWork' -count=1` | passed | exit 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 2.462s`. |
| Pruebas focalizadas WU2 con race | S1-S5 | sí | `go test -race ./cmd/pandorx -run 'TestJobStdio|TestJobAnswerRejectsTextAndSelectionsTogether|TestDelegatedRolesCannotCreateWork' -count=1` | passed | exit 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 3.976s`. |
| Pruebas focalizadas WU2 | S1-S5 | sí | `go test ./cmd/pandorx -run 'TestJobStdio|TestJobAnswerRejectsTextAndSelectionsTogether|TestDelegatedRolesCannotCreateWork' -count=1` | passed | exit 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 0.461s`. |
| Paquete completo con entorno heredado | S1-S5 | no (ejecución suplementaria, bloqueada por el rol del harness) | `go test ./cmd/pandorx` | failed | exit 1; los tests de `delegate` recibieron `delegated role "implementer" cannot run this command`; repetir sin esa variable aisló el efecto. |
| Paquete completo sin rol delegado heredado | S1-S5 | sí | `env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx` | passed | exit 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 98.781s`. |
| Formato/espacios del árbol | S1-S5 | sí | `git diff --check` | passed | exit 0; salida vacía. |
| Espacios del commit WU1 | S1, S2, S4, S5 | sí | `git show --check --oneline 044bc7f` | passed | exit 0; mostró `044bc7f feat(job): add stdio subscription transport (WU1)` sin hallazgos. |
| Tamaño WU1 contra base real | S1, S2, S4, S5 | sí | `pandorx pdd pr-size --base origin/develop --head 044bc7f` | passed | exit 0; `+594 -1, 595/600`; warning: supera recomendación 400. No hay link de log persistido. |
| Tamaño con ref local `develop` | S1, S2, S4, S5 | no (ref local obsoleto; base real es `origin/develop`) | `pandorx pdd pr-size --base develop --head HEAD` | failed | exit 1; `+850 -1, 851/600`; el merge-base local fue `ddd09e3`, no la base vigente `47c94f6`. |
| Tamaño WU2 original contra PR1 (antes de la corrección) | S3-S5 | no (medición histórica) | `pandorx pdd pr-size --base 044bc7f --head HEAD` | passed | exit 0; `+386 -28, 414/600`; warning: supera objetivo recomendado de 400 por 14 líneas, sin exceder el límite absoluto. |
| Reproducción pre-fix del ACK ambiguo | S3-S5 | no (fallo rojo esperado antes de corregir) | `gofmt -w cmd/pandorx/job_stdio.go cmd/pandorx/job_stdio_test.go && go test ./cmd/pandorx -run '^TestJobStdioAnswerAcknowledgesCommittedResumeWhenPostMutationStepsFail$' -count=1` | failed | exit 1; RPC devolvió `job unavailable`, no se intentó el runner tras el error de cierre, no hubo diagnósticos; el test confirmó que el Job ya había quedado `queued`. Sin enlace: no se persistió artefacto de salida. |
| Regresión post-mutación y flujo normal con race | S3-S5 | sí | `gofmt -w cmd/pandorx/job_stdio.go cmd/pandorx/job_stdio_test.go && go test -race ./cmd/pandorx -run 'TestJobStdioAnswerAcknowledgesCommittedResumeWhenPostMutationStepsFail|TestJobStdioProcessAnswersNeedsInputAndPublishesDurableTransition' -count=1` | passed | exit 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 2.717s`. Sin enlace: no se persistió artefacto de salida. |
| Pruebas focalizadas WU2 tras corrección con race | S1-S5 | sí | `go test -race ./cmd/pandorx -run 'TestJobStdio|TestJobAnswerRejectsTextAndSelectionsTogether|TestDelegatedRolesCannotCreateWork' -count=1` | passed | exit 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 4.167s`. Sin enlace: no se persistió artefacto de salida. |
| Espacios del commit de corrección | S3-S5 | sí | `git show --check --oneline b742cb0` | passed | exit 0; mostró `b742cb0 fix(job): acknowledge accepted stdio answers after runner failure` sin hallazgos. |
| Tamaño WU2 actualizado contra PR1 | S3-S5 | sí | `pandorx pdd pr-size --base 044bc7f --head b742cb0` | passed | exit 0; `+458 -32, 490/600`; advertencia de superar 400, debajo del límite 600. Sin enlace: no se persistió artefacto de salida. |
| `git diff --check` tras la corrección | S3-S5 | sí | `git diff --check` | passed | exit 0; salida vacía en la revisión del diff previo al commit. |
| CI remoto | S1-S5 | no | Sin job CI invocado | not_run | No se abrió PR ni se lanzó CI, según la instrucción; no hay logs que verificar. |
- PR2 debe medirse con `pandorx pdd pr-size --base 044bc7f --head <WU2_HEAD>`; el gate máximo por PR es 600 líneas.
- No afirmar compatibilidad con MCP, Wails ni hosts específicos: la evidencia demuestra solo el contrato STDIO local y sus flujos aprobados.

## 9. Memoria y procedencia
- Contexto del proyecto: `pandorx memory search "local IPC stdio transport architecture protocol subscription"` no encontró una decisión aprobada para el binding A25; sí confirmó el contrato A24 y su linaje de implementación. El acceso inicial sin permiso al almacén falló por SQLite `unable to open database file`; se repitió con el acceso previsto y la consulta terminó.
- Código caracterizado en `develop`/`origin/develop` `47c94f6`: `cmd/pandorx/main.go`, `cmd/pandorx/job_events.go`, `cmd/pandorx/job_answer.go`, `cmd/pandorx/delegated_guard.go`, `docs/architecture/runtime-characterization-v1.md` y `docs/architecture/job-subscription-protocol-v1.md`.
- Issue #51: requiere aceptar una petición, emitir eventos, reservar stdout al protocolo, diagnóstico en stderr y validar que un cliente intercambia un mensaje mientras recibe eventos. A24 (#50) quedó integrada por PR #124.
- Fuentes técnicas consultadas: [JSON-RPC 2.0 specification](https://www.jsonrpc.org/specification) (transporte agnóstico, correlación request/response, notificaciones unidireccionales); [MCP TypeScript SDK v2 STDIO guide](https://ts.sdk.modelcontextprotocol.io/v2/serving/stdio) como referencia del patrón de proceso hijo/stdin/stdout, stderr y EOF, sin adoptar el protocolo MCP.
- Al completar la implementación, registrar una memoria de proyecto si el binding se aprueba como decisión durable y citar PR/commit. La propuesta de este PDD no se registra como decisión aprobada antes de la aprobación humana.
- En esta reanudación, `pandorx memory search "A25 job subscription stdio transport WU1 WU2 boundaries and approved PDD"` no pudo consultar memoria: la base del proyecto no está inicializada (`database not found`). No se usó ni modificó otra base.