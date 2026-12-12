# Task: Auditar eventos de grupo y actividad individual (A18)

Slug: audit-group-events-a18
Status: active
Date: 2026-12-12

## Context

Auditar eventos de grupo y actividad individual (A18)

## Specs

S1. Inventariar el modelo de eventos: Trazar los tipos, productores, tablas, claves, cursores e índices de eventos de grupo y por job; identificar si logs y snapshots de estado son almacenes o señales separadas.
S2. Auditar atomicidad y ciclo de vida: Seguir las transiciones de job y eventos hasta sus transacciones SQLite; determinar qué transiciones producen evento, cuándo se emite y qué garantías de atomicidad e idempotencia existen.
S3. Auditar consumidores, retención y datos sensibles: Mapear CLI y consumidores del repositorio, semántica de cursores/paginación, alcance por grupo/job, retención o ausencia de ella y campos potencialmente sensibles; contrastar con pruebas existentes.
S4. Recomendar evolución mínima y registrar evidencia: Documentar brechas y una decisión verificable sobre reutilizar o ampliar el mecanismo sin duplicarlo; definir qué debe abordar A19 para persistir un primer evento durable. No cambiar código de producción ni esquema en A18.

## Tasks

- [ ] T1: Trazar tipos, productores y persistencia de eventos
- [ ] T2: Verificar atomicidad, transiciones y límites de cursor
- [ ] T3: Mapear consumidores, retención, sensibilidad y pruebas
- [ ] T4: Registrar recomendación para A19 y evidencia revisable

## Log

- L1: Task scaffolded for slug "audit-group-events-a18": Auditar eventos de grupo y actividad individual (A18).
