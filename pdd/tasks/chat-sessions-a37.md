# Task: [A37] Conversaciones y sesiones de chat: identidad por tarea y registro de mensajes

Slug: chat-sessions-a37
Status: proposed
Date: 2026-12-18
Epic: [#71](https://github.com/yan2005dris-afk/pandorx-harness/issues/71)

## Context

A37 pide auditar las conversaciones y sesiones de chat (A37.1) y registrar
mensajes por tarea/run mediante los puertos existentes (A37.2), con identidad y
orden definidos y la migración y compatibilidad de las sesiones existentes
verificadas. A37.1 y una primera A37.2 se mergearon en
[#170](https://github.com/yan2005dris-afk/pandorx-harness/pull/170); después se
integraron A33-A36. La re-auditoría (`docs/architecture/chat-sessions-a37.md`)
confirma que el payload v2 y el orden total ya existen, pero que la sesión sigue
siendo única por workspace, ningún camino de producción escribe
`TaskID`/`LineageID`, los turnos del flujo formal no se persisten y no hay
verificación de migración para la identidad nueva. El contrato está en el ADR
0041. Esta unidad no implementa código de producción.

## Specs

S1. Conversación identificada por `(workspace, tarea)` con id estable; el hilo
del workspace es el alcance vacío y no se reescribe.
S2. Sesión de tarea perezosa; el flujo formal usa la sesión activa.
S3. Mensajes con `task_id`/`lineage_id` opcionales; el store no los inventa y no
duplica el `run_id`.
S4. Turnos formales (plan, decisión, resultado) persistidos; los
conversacionales se etiquetan cuando conocen su tarea.
S5. Secuencia monótona por sesión asignada por el store; re-guardar no reordena.
S6. Migración aditiva, idempotente y verificada sobre una base previa legacy.
S7. Handle del proveedor desacoplado de la persistencia; su lifecycle es A45.1.
S8. Puertos y repositorio existentes: sin segundo store ni servicio paralelo.
S9. Ningún código cierra issues y no se añade MCP; #71 sigue abierta.
S10. Entrega documental validada, sin push, PR ni cierre de issues.

## Out of scope

- Implementar las WUs: este work item solo entrega documentos.
- Propiedad/lifecycle de la sesión del proveedor, IPC y terminal (A45.1).
- DTO de Studio (A46.1) y mutaciones de checkpoint (A46.2/A38).
- Unificar el turno de la TUI con `send_message`/`manage_session`.
- Retención, redacción o borrado del contenido.
- Crear issues individuales o cerrar la épica #71.

## Acceptance criteria

- [ ] Re-auditoría con citas archivo:línea que no duplique A37.1/A37.2 (#170) ni
      A35/A36.
- [ ] A37.2 confirmada, acotada o descartada con justificación; unidades
      clasificadas como necesarias, diferidas o descartadas.
- [ ] ADR 0041 con identidad de conversación, identidad y orden de mensajes,
      puertos existentes, migración aditiva y desacople del proveedor.
- [ ] Plan con secciones 1-7 canónicas, WUs ≤600 líneas y estimación total.
- [ ] Plan validado con `pdd validate plan` y cambio medido con `pdd pr-size`.
- [ ] Sin cambios de producción, push, PR ni cierre de issues.

## Evidence

- Auditoría y ADR: `docs/architecture/chat-sessions-a37.md`,
  `docs/decisions/0041-chat-conversation-identity.md`.
- Plan y evidencia: `pdd/progress/chat-sessions-a37.md`.

## Tasks

- [x] T1 (WU1): identidad de conversación por `(workspace, tarea)` con hilo
      legacy intacto y sesión activa en el flujo (S1, S2).
- [x] T2 (WU2): registrar `task_id`/`lineage_id` y persistir turnos formales
      (S3, S4).
- [x] T3 (WU3): secuencia monótona por sesión con migración aditiva (S5).
- [x] T4 (WU4): verificación de migración y compatibilidad, informe de solo
      lectura y documentación (S6, S7, S9).

## Log

- L1 (2026-12-18): unidad documental en `feat/a37-chat-sessions-audit` sobre
  `origin/develop` `3a6ab1d`: re-auditoría post A33-A36, ADR 0041 y plan con
  cuatro WUs. Sin código de producción, push ni PR.
- L2 (2026-12-18): WU1 en `feat/a37-conversation-identity-wu1`: identidad de conversación por tarea (payload v3) y sesión activa en el flujo; sin DDL.
- L3 (2026-12-18): WU2 en `feat/a37-message-identity-wu2`, apilada sobre WU1: los mensajes de la TUI llevan la identidad de la conversación activa y los turnos formales (plan, decisión, resultado) se persisten por el puerto existente en una sola ruta de escritura; sin DDL.
- L4 (2026-12-18): WU3 en `feat/a37-message-sequence-wu3`, apilada sobre WU2: `chat_messages.seq` por sesión, asignada por el store en la misma transacción, lectura por secuencia con fallback `(created_at, id)`, migración aditiva v19 -> v20 con backfill e índice; pruebas de empates, re-guardado, dos conexiones, esquema fresco vs migrado, rollback y payloads v1-v3.
- L5 (2026-12-18): WU4 en `feat/a37-chat-verification-wu4`, apilada sobre WU3: prueba de compatibilidad con fixture de workspace v19 real (orden y payloads preservados, sesión y punteros de tarea intactos, conversación de tarea sin colisión), R8 de solo lectura en `pdd doctor` (schema no soportado, mensaje de tarea sin identidad, tarea sin conversación, handle sin mensaje y fila sin `seq` en v20) y documentación con el mapa criterio de la épica -> prueba.
