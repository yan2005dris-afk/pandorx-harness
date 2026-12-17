# Task: [A40.1] Auditar políticas y fronteras de autorización existentes

Slug: authorization-boundaries-audit-a40
Status: progress
Date: 2026-12-17

## Context

Auditar las políticas y fronteras de autorización existentes de Pandorx en `develop` (`98f4c98`): CLI, superficie MCP disponible, worker, revisión/checkpoints, `internal/governance`, la guarda `requireParentOrchestrator` y las comprobaciones repartidas por `internal/project`. El resultado es documental: mapa entrada → comprobación → política con archivo:línea, bypass posibles, políticas duplicadas o inconsistentes, riesgos y confirmación o descarte de las unidades siguientes (A40.2 y las consumidoras A39.2, A36.3, A46.2). No modifica código de producción ni propone implementación.

## Specs

S1. Mapear entradas y comprobaciones: Identificar los puntos de autorización de la CLI, la superficie MCP disponible, el worker, la revisión/checkpoints, `internal/governance` y `internal/project`; registrar comprobación, política y archivo:línea, distinguiendo identidad, estado, recurso y seguridad del SO.
S2. Identificar bypass posibles: Describir cómo se elude cada frontera (entorno heredado, entradas no protegidas, política de proyecto versionable, workspace/DB controlados, checkpoints omitibles o repetibles, límite de cuenta) y diferenciar barrera de seguridad de guardarraíl.
S3. Detectar políticas duplicadas o inconsistentes: Señalar la misma política implementada en varios lugares con decisiones distintas y contradicciones entre documentación, datos y código.
S4. Confirmar o descartar unidades siguientes: Decidir si A40.2 se confirma y si A39.2, A36.3 y A46.2 mantienen sus dependencias, sin proponer implementación.
S5. Registrar evidencia, riesgos y límites: Documentar riesgos y preguntas abiertas; validar estructura PDD y tamaño del cambio.

## Tasks

- [x] T1: Mapear entradas, comprobaciones y políticas con referencias de source
- [x] T2: Enumerar bypass posibles y clasificar barrera frente a guardarraíl
- [x] T3: Detectar políticas duplicadas o inconsistentes
- [x] T4: Confirmar A40.2 y revisar dependencias de A39.2, A36.3 y A46.2
- [x] T5: Escribir informe de arquitectura y validar el plan PDD

## Log

- L1: Ticket creado para la unidad A40.1 de la épica #74, en el worktree `authorization-boundaries-audit-a40`.
- L2: Auditoría read-only en la base 98f4c98; mapeadas guardas de rol, política de delegación, lease de Job, transiciones por actor, checkpoints de revisión/plan, IPC STDIO/broker y guards de hooks.
- L3: Documentados 11 bypass posibles y 8 políticas duplicadas o inconsistentes; A40.2 confirmada; A39.2, A36.3 y A46.2 conservadas como consumidoras del mapa.
- L4: Informe en `docs/architecture/authorization-boundaries-a40.md`; sin cambios de producción ni tests ejecutados.
