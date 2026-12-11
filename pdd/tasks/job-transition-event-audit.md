# Task: Auditoría durable de transiciones del Job

Slug: job-transition-event-audit
Status: plan
Date: 2026-12-10

## Context

La issue [#87](https://github.com/yan2005dris-afk/pandorx-harness/issues/87) sigue a la máquina de estados integrada en el PR #86. La issue #7 ya está cerrada y el PDD de ese trabajo fue normalizado en el PR #88.

La inspección de `origin/develop` encontró cobertura parcial que debe preservarse y documentarse:

- `delegation_group_events` ya guarda eventos `job_state` para jobs con `group_id`, mediante los triggers `trg_delegation_group_job_insert` y `trg_delegation_group_job_state`.
- El stream de grupo guarda el estado destino, lineage y cursor, y `ListGroupEvents` lo consulta de forma durable.
- Los jobs sin grupo no aparecen en ese stream. El trigger de estado ignora `running → running`, por lo que tampoco registra recuperación de lease. Los eventos actuales no incluyen estado anterior, actor, causa ni generación de lease.
- `run_flow.EventSink` y `EventWriter` informan progreso de ejecución; no reemplazan un journal durable de transiciones.

La descripción de #87 es correcta al hablar de ausencia de historial general, pero el PDD de #7 dice que los eventos existentes eran solo de publicación de PR. Esa descripción debe corregirse como parte del trabajo.

## Specs

- **S1 — Inventario y corrección documental:** mapear todos los escritores y consumidores actuales, incluidos triggers, `ListGroupEvents` y el stream efímero de `run_flow`; actualizar el PDD para reflejar su cobertura parcial.
- **S2 — Contrato del evento:** definir los eventos de alta, claim, recuperación, terminales, pausas, reanudaciones y resolución humana/administrativa. Incluir job, secuencia, tipo, estado anterior/nuevo, categoría de actor, código de causa seguro, lineage cuando aplique y timestamp. No guardar prompts, respuestas, output ni mensajes libres de error.
- **S3 — Persistencia atómica:** persistir cada evento en la misma transacción SQLite que su mutación protegida por CAS. Si falla el append, revertir la transición. Los CAS perdedores y las transiciones rechazadas no producen evento.
- **S4 — Cobertura completa:** auditar transiciones de todos los jobs, agrupados o no, y registrar la recuperación `running → running` como evento distinto. Heartbeats ordinarios no son transiciones y no generan eventos.
- **S5 — Consulta y retención:** exponer historial ordenado y paginado por cursor desde la capa de aplicación y un comando CLI de solo lectura. Definir retención inicial sin borrar automáticamente evidencia.
- **S6 — Compatibilidad y verificación:** conservar el contrato de `ListGroupEvents` y eventos PR; probar upgrade de DB existente, rollback por fallo de append, concurrencia con dos conexiones SQLite, cobertura por transición y ausencia de datos sensibles.

## Tasks

- [ ] T1: Caracterizar triggers, streams, writers y consumidores sobre `develop`.
- [ ] T2: Aprobar esquema/taxonomía del evento y la estrategia para mantener compatible el stream de grupos.
- [ ] T3: Implementar journal, migración/DDL idempotente y escritura transaccional con CAS.
- [ ] T4: Implementar consulta paginada y comando `pandorx job events`.
- [ ] T5: Añadir pruebas de atomicidad, concurrencia, recuperación, privacidad y compatibilidad; actualizar PDD e issue #87.
