# Task: [A46] Contratos Task, Run y conversación para Studio

Slug: studio-contracts-a46
Status: progress
Date: 2026-12-20
Issue: [#80](https://github.com/yan2005dris-afk/pandorx-harness/issues/80)
Plan: `pdd/progress/studio-contracts-a46.md`

## Context

Studio necesita leer Tasks, Runs y conversaciones y mutar checkpoints y revisiones sin depender de structs internos de Go ni abrir SQLite. Esta unidad define los contratos (envelope versionado, DTO de lectura, comandos con command id y versión esperada, errores estables) con fixtures versionados que A47 (#81) validará en Go y TypeScript.

## Specs

S1. Envelope versionado `pandorx.studio.<tipo>/v<n>`; versión mayor desconocida se rechaza y los campos nuevos son aditivos.
S2. DTO explícitos, nunca structs internos; no se exponen rutas, lease, claimed_by ni deduplicación interna.
S3. Error con `code`, `message`, `retryable` y `details`, con un conjunto cerrado de códigos.
S4. `command_id` idempotente: mismo payload devuelve el mismo resultado; otro payload es `invalid_request`.
S5. Versión esperada en toda mutación; versión obsoleta es `stale_version` con `expected`/`current`.
S6. Aceptación (`accepted`) separada de transición confirmada (`transition.confirmed`).
S7. Autorización declarada: orquestador raíz; rol delegado recibe `unauthorized` sin fuga de datos.
S8. Fixtures versionados por DTO y por error relevante.
S9. Sin reglas nuevas de gobernanza, sin MCP nuevo, sin cerrar #80.

## Out of scope

- Implementar handlers o el repositorio de Studio; Wails/TypeScript (A47).
- Reglas nuevas de gobernanza (se citan A38/A40), PTY/terminales (U08), decidir el repositorio definitivo de Studio.

## Tasks

- [x] T1 (A46.1): definir DTO de lectura de Task, Run y conversación.
- [x] T2 (A46.2): definir contratos de mutación de checkpoint y revisión.
- [x] T3: escribir y validar los fixtures versionados.

## Log

- L1 (2026-12-20): task y plan scaffolded para "studio-contracts-a46" desde la issue #80.
- L2 (2026-12-20): A46.1 y A46.2 entregadas en `docs/architecture/studio-contracts-a46.md` con 9 fixtures en `docs/architecture/fixtures/studio-contracts/`; envelope, errores cerrados, command id, versión esperada y aceptación separada de confirmación. Sin código de producción.
