# Plan: [A46] Contratos Task, Run y conversación para Studio

Status: plan
Fecha: 2026-12-20
Issue: [#80](https://github.com/yan2005dris-afk/pandorx-harness/issues/80)
Base: `origin/develop` `60d6514`

## 1. Descripción y alcance

Studio (cliente de escritorio) necesita leer Tasks, Runs y conversaciones, y mutar checkpoints y revisiones, sin depender de structs internos de Go ni abrir SQLite. Esta unidad define los contratos: envelope versionado, DTO de lectura, comandos de mutación con command id y versión esperada, y un modelo de errores estable, con fixtures versionados.

Alcance:

1. A46.1: DTO de lectura de Task (lista y detalle), Run y conversación, con fixtures.
2. A46.2: contratos de mutación de respuesta a checkpoint y de decisión de revisión, con aceptación distinta de transición confirmada.

Fuera de alcance: implementar handlers, el repositorio de Studio, Wails/TypeScript (A47 #81), reglas de gobernanza nuevas (se citan A38/A40), PTY/terminales (U08). No se decide el repositorio definitivo de Studio.

Tamaño estimado: M (~250-400 líneas de documentación y fixtures).
Estrategia de entrega: Single PR a develop, máximo 600 líneas contra su base inmediata.

## 2. Dependencias previas

Verificado en `origin/develop` `60d6514`:

| Capacidad | Dónde existe hoy |
|---|---|
| Task en el tablero SQLite | `internal/pdd/app/board/board.go:49-83` (`Task`, `Subtask`, `Revision` CAS) |
| Contrato de eventos IPC | `docs/architecture/job-subscription-local-ipc-v1.md`; `project.DelegateJobEvent` |
| ExecutionRun | `internal/project/domain/execution_run.go:90-101` (sin tags JSON; DTO propio) |
| Checkpoint humano | `internal/shared/domain/input_question.go:16`; `internal/project/domain/delegate_checkpoint.go:89-100` (`command_id`) |
| Aprobación PDD | `internal/pdd/domain/approval.go:74-78,134-140` (`idempotency_key`, `request_hash`) |
| Autorización | `internal/orchestration/app/run_flow/authorization.go`; ADR 0032, ADR 0040 |
| Conversación | `internal/chat/domain/chat.go` (ADR 0041) |

Dependencias de issue: A24 (#50), A33.1, A36.1, A38.1, A40.1, todas resueltas en su alcance. A47 (#81) consumirá estos contratos con fixtures compartidos Go/TypeScript.

## 3. Specs numeradas

- **S1 - Envelope versionado.** Todo payload lleva `schema` con forma `pandorx.studio.<tipo>/v<n>`; un cliente rechaza una versión mayor desconocida y los campos nuevos son aditivos y opcionales.
- **S2 - DTO de lectura, no structs internos.** Task, Run y conversación se proyectan en tipos de contrato explícitos; ningún campo interno (rutas del workspace, `ExpectedRevision`, lease, claimed_by) se expone.
- **S3 - Errores estables.** Un envelope de error con `code`, `message`, `retryable` y `details`; los códigos son un conjunto cerrado (`invalid_request`, `unauthorized`, `not_found`, `stale_version`, `invalid_state`, `duplicate_command`, `unavailable`).
- **S4 - Command id e idempotencia.** Cada mutación lleva `command_id`; repetir el mismo command id con el mismo payload devuelve el mismo resultado sin mutar dos veces, y con otro payload es `invalid_request`.
- **S5 - Versión esperada.** Toda mutación lleva la revisión/generación esperada; una versión obsoleta es `stale_version` con la versión actual en `details`.
- **S6 - Aceptación no es confirmación.** La respuesta separa `accepted` (el comando quedó registrado) de `state` (la transición durable observada): un cliente nunca presenta una aceptación como transición hecha.
- **S7 - Autorización declarada.** El contrato nombra quién puede mutar (orquestador raíz, rol delegado rechazado) y devuelve `unauthorized` sin filtrar datos del dueño.
- **S8 - Fixtures versionados.** Cada DTO y cada error relevante tienen un fixture JSON de ejemplo, versionado con el `schema`, reutilizable por A47 en Go y TypeScript.
- **S9 - Compatibilidad y gobernanza.** Sin reglas nuevas de gobernanza, sin MCP nuevo, sin segundo store de conversaciones y sin cerrar #80 ni issues relacionados.

## 4. Contrato de entrada

Issue #80 completa; auditorías A33, A36, A38, A40 y A24; ADR 0013, 0032, 0033, 0036-0041, 0044, 0048; código citado en §2. No se requiere credencial, proveedor ni servicio externo.

## 5. Contrato de salida

`docs/architecture/studio-contracts-a46.md` con el envelope, los DTO de lectura, los dos comandos de mutación, el modelo de errores y el mapa criterio→fixture; fixtures JSON en `docs/architecture/fixtures/studio-contracts/`; sin código de producción.

## 6. Seguridad y resiliencia

Este trabajo es documental: define contratos, no ejecuta proveedores ni abre bases del usuario. Los fixtures usan ids y datos ficticios, sin rutas reales ni secretos. Se documenta qué campos nunca se exponen (rutas del workspace, lease, claimed_by, handle completo) y qué errores no filtran datos del dueño.

- **Destructive Testing Plan:** no aplica: no hay código que ejecutar. La validación es la revisión del documento y la coherencia de los fixtures con los `schema` declarados.

## 7. Archivos afectados

- `docs/architecture/studio-contracts-a46.md`
- `docs/architecture/fixtures/studio-contracts/` (fixtures JSON)
- `pdd/tasks/studio-contracts-a46.md`, `pdd/progress/studio-contracts-a46.md`
