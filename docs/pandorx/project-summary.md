# Estado actual de Pandorx

Pandorx es un harness en Go para configurar agentes de programación y ejecutar
trabajo gobernado por roles, con un flujo de orquestación, implementación,
revisión, linaje persistido y recibos de ejecución. Esta página describe el
estado comprobado en el código; las decisiones históricas están en
[`../decisions/`](../decisions/) y las posibilidades no aprobadas en
[`futuro-no-comprometido.md`](./futuro-no-comprometido.md).

## Prioridad actual

La prioridad es completar y consolidar la **TUI inicial**. La TUI ya tiene un
menú de entrada con opciones para instalar configuración en agentes, detectar
agentes, configurar modelos por rol, gestionar proveedores y credenciales, y
entrar al chat con el Orquestador para ejecutar un flujo. No es correcto
describirla como inexistente o como trabajo futuro.

El chat es una superficie activa de la TUI: conversa con el Orquestador, inicia
el flujo conversacional, ofrece comandos rápidos y presenta un monitor de
ejecución. La meta
inmediata es consolidar esta experiencia y sus capacidades existentes, no
construir otra interfaz.

Una interfaz de escritorio podría considerarse después, pero no es el siguiente
hito comprometido. El árbol actual no contiene `cmd/pandorx-gui` ni adapters
desktop; las decisiones previas sobre Wails se leen como historia, no como plan
vigente.

## Superficies actuales

| Superficie | Estado | Qué ofrece |
|---|---|---|
| CLI (`cmd/pandorx`) | Activa | Setup, configuración, detección, catálogo de capacidades, ejecución de flujos e inspección de linajes. |
| TUI (`internal/orchestration/adapters/tui`) | Activa; prioridad actual | Menú de configuración y chat del Orquestador con monitor de ejecución. |
| Escritorio Wails | No presente en el árbol actual | Posibilidad futura no comprometida. |

## Capacidades del harness

- El modelo de roles tiene tres perfiles: Orchestrator, Implementer y
  Reviewer. El Planner se consolidó en el Orchestrator, que ejecuta la fase
  `plan`; el flujo pausa en `awaiting_plan_approval` hasta que la persona
  decide, antes de invocar al Implementer.
- El Verifier del sandbox es una herramienta externa de evaluación para producir
  evidencia de la tesis; no es un rol ni parte del runtime de Pandorx.
- Flujos con ciclo de
  corrección acotado.
- Persistencia de linajes y recibos; catálogos de perfiles, skills y servidores
  MCP.
- Configuración de credenciales y modelos, y detección de CLIs de agentes.
- Integración con proveedores según los adapters registrados; consultar el
  inventario del [CLI y configuración](./cli-configuracion-estado.md) antes de
  afirmar soporte por proveedor.

## Arquitectura

El código está organizado bajo `internal/` por bounded contexts (`agents`,
`chat`, `governance`, `orchestration`, `shared` y `workspace`), con capas de
`domain/`, `application/` y `adapters/`. El entrypoint actual es `cmd/pandorx/`.

## Fuente de estado y mantenimiento

Este resumen debe verificarse contra el código al actualizarse. La TUI se
implementa en `internal/orchestration/adapters/tui/`; el comando `pandorx setup`
se conecta desde `cmd/pandorx/setup_cmd.go`. El roadmap vigente está en
[`roadmap.md`](./roadmap.md), y las instrucciones prácticas en
[`../app/README.md`](../app/README.md).
