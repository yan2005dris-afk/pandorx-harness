# Task: Studio Chat: borrador persistente, paleta accesible y remitente localizado

Slug: studio-chat-polish-u09
Status: active
Date: 2026-12-31

## Context

Corrige hallazgos de la crítica impeccable del Chat (lineage d06d2daaa9959189). S1 (F2, P1): el borrador del composer se conserva por conversación al salir de la vista Chat y volver (estado elevado o sessionStorage por clave workspace+conversación; se limpia al enviar). S2 (F1, P1): la paleta de comandos de ChatPanel expone semántica listbox/option con aria-activedescendant desde el textarea y aria-selected en la opción activa, sin cambiar la navegación por teclado existente. S3 (F5, P2): el remitente del mensaje se muestra localizado ('Tú'/'Orquestador' en es, 'You'/'Orchestrator' en en) con nuevas claves i18n en vez de imprimir message.role. Fuera de alcance: lineage/receipt por turno (F4) y mensajes de error (F6). TDD con vitest en studio/frontend; verificar con bunx tsc --noEmit y bun run test.

## Specs

S1. Studio Chat: borrador persistente, paleta accesible y remitente localizado: Corrige hallazgos de la crítica impeccable del Chat (lineage d06d2daaa9959189). S1 (F2, P1): el borrador del composer se conserva por conversación al salir de la vista Chat y volver (estado elevado o sessionStorage por clave workspace+conversación; se limpia al enviar). S2 (F1, P1): la paleta de comandos de ChatPanel expone semántica listbox/option con aria-activedescendant desde el textarea y aria-selected en la opción activa, sin cambiar la navegación por teclado existente. S3 (F5, P2): el remitente del mensaje se muestra localizado ('Tú'/'Orquestador' en es, 'You'/'Orchestrator' en en) con nuevas claves i18n en vez de imprimir message.role. Fuera de alcance: lineage/receipt por turno (F4) y mensajes de error (F6). TDD con vitest en studio/frontend; verificar con bunx tsc --noEmit y bun run test.

## Tasks

- [x] T1: Implementación del work item

## Log

- L1: Task scaffolded for slug "studio-chat-polish-u09": Studio Chat: borrador persistente, paleta accesible y remitente localizado.
- L2: Implementados S1–S3 con pruebas Vitest; evidencia de validación registrada en `pdd/progress/studio-chat-polish-u09.md`.
