# Task: [A37.1] Auditar sesiones y mensajes de chat existentes

Slug: chat-sessions-audit-a37
Status: active
Date: 2026-12-17

## Context

Épica #71 (A37, Conversaciones y sesiones de chat), unidad A37.1. Depende de A01
(#27), ya cerrada. La unidad es de contraste: mapear qué existe hoy de sesiones,
mensajes, persistencia, proveedor y relación con tareas/runs antes de comprometer
A37.2. Es trabajo documental; no modifica código de producción.

## Specs

S1. Mapear la composición y las superficies del chat: Identificar dónde se compone el chat (CLI, TUI, adapters), qué comandos lo exponen y qué servicios de `internal/chat` están realmente cableados frente a los que solo existen en tests; distinguir la superficie vigente de la histórica Wails que ya no está en el árbol.

S2. Inventariar modelo, persistencia y ciclo de vida: Trazar `ChatSession`, `ChatMessage`, `manage_session`, `send_message`, `compact_context` y el repositorio SQLite; documentar tablas, claves, índices, identidad de sesión y mensaje, orden, límites, transacciones, validaciones y migración/compatibilidad de payloads.

S3. Trazar proveedor, modelo y sesión del proveedor: Seguir cómo se resuelve el modelo del orquestador por turno, cómo viajan `SessionID`/`History` y la procedencia por mensaje, qué adapters mantienen sesión propia y qué se persiste (o no) de esa relación.

S4. Contrastar con tareas/runs y registrar lagunas y decisión: Comparar la conversación con `tasks`, `lineages` y el árbol `pdd/`; documentar qué identidad falta para una conversación por tarea, riesgos, límites y si A37.2 se confirma o descarta, sin proponer implementación.

## Tasks

- [x] T1: Mapear composición, superficies y cableado de `internal/chat`
- [x] T2: Inventariar modelo, persistencia, identidad, orden y migración
- [x] T3: Trazar proveedor/modelo/sesión y relación con tareas/runs
- [x] T4: Registrar lagunas, riesgos, decisión de seguimiento y evidencia PDD

## Log

- L1: Task scaffolded for slug "chat-sessions-audit-a37": [A37.1] Auditar sesiones y mensajes de chat existentes.
- L2: Auditoría documental read-only en base 98f4c98; mapeados TUI de `pandorx setup`, servicios de chat cableados solo en tests, tablas `chat_sessions`/`chat_messages`, sesión del proveedor y columnas muertas de `tasks`.
- L3: Ejecutados `go build` y los tests de `internal/chat`, chat de la TUI y `setup_chat`; sin cambios de producción. PDD validado localmente; A37.2 confirmada como necesaria y A38/A45/A35 no verificables en este worktree.
- L4: A37.2 implementada en la misma rama: identidad task/lineage nullable en el payload v2 (v1 sigue leyéndose), orden determinista con LIMIT en SQL, contador solo para mensajes nuevos y `SaveMessage` atado a una sesión existente. Sin migración DDL: el esquema workspace sigue en 12. A37.3 (unificación TUI/`send_message`) queda pendiente.
