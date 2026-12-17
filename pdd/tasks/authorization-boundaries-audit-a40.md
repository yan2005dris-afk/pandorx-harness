# Task: [A40] Políticas y autorización: auditoría y comprobación compartida

Slug: authorization-boundaries-audit-a40
Status: progress
Date: 2026-12-17

## Context

Auditar las políticas y fronteras de autorización existentes de Pandorx en `develop` (`98f4c98`): CLI, superficie MCP disponible, worker, revisión/checkpoints, `internal/governance`, la guarda `requireParentOrchestrator` y las comprobaciones repartidas por `internal/project`. El resultado es documental: mapa entrada → comprobación → política con archivo:línea, bypass posibles, políticas duplicadas o inconsistentes, riesgos y confirmación o descarte de las unidades siguientes (A40.2 y las consumidoras A39.2, A36.3, A46.2). No modifica código de producción ni propone implementación.

A40.2 implementa después la comprobación compartida en el borde del caso de uso: misma guarda para todas las entradas del mismo caso de uso, política de proyecto solo restrictiva y checkpoint de revisión con decisión explícita de máquina.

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
- [x] T6: Centralizar `RequireParentOrchestrator` en `run_flow` y documentarlo como guardarraíl
- [x] T7: Hacer que la política de proyecto solo restrinja sobre la de máquina
- [x] T8: Guardar `review rerun`/`lineage review`, `run --plan-decision`, escrituras de política y `job pr-published`
- [x] T9: Exigir decisión explícita de máquina para `--auto-review`
- [x] T10: Probar cada entrada protegida y no protegida y documentar pendientes

## Log

- L1: Ticket creado para la unidad A40.1 de la épica #74, en el worktree `authorization-boundaries-audit-a40`.
- L2: Auditoría read-only en la base 98f4c98; mapeadas guardas de rol, política de delegación, lease de Job, transiciones por actor, checkpoints de revisión/plan, IPC STDIO/broker y guards de hooks.
- L3: Documentados 11 bypass posibles y 8 políticas duplicadas o inconsistentes; A40.2 confirmada; A39.2, A36.3 y A46.2 conservadas como consumidoras del mapa.
- L4: Informe en `docs/architecture/authorization-boundaries-a40.md`; sin cambios de producción ni tests ejecutados.
- L5: A40.2 implementada: la guarda compartida vive en `run_flow.RequireParentOrchestrator`; el proyecto ya no autoriza solo; `--auto-review` exige decisión de máquina; `job pr-published` recibe la guarda de `job children`; pruebas en `cmd/pandorx/authorization_boundaries_test.go`.
- L6: Fuera de esta unidad: unificación de workspace/DB y aplicación local de la allowlist; documentadas con su división harness/servidor MCP externo.
