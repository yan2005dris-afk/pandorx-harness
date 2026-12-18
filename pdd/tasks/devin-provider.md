# Task: Soporte de Devin CLI como proveedor

Slug: devin-provider
Status: proposed
Date: 2026-12-18

## Context

Soporte de Devin CLI (Cognition) como proveedor `devin` del harness (#204).
Plan en `pdd/progress/devin-provider.md`. No hay ADR: las decisiones
propuestas (D1–D5 del plan) se aprueban en la revisión del plan.
Construye sobre la arquitectura de adaptadores CLI existente (`cliexec`,
puerto `Provider`, materializer de capacidades, continuidad de sesión) y sobre
JOB-09 (árbol de procesos), JOB-10 (capacidades requeridas y rate limit
tipado) y #161 (timeout por intento).

## Specs

- S1. Adaptador `devin` que implementa `run_flow.Provider` sobre `cliexec` (`devin -p -- <prompt>`).
- S2. Invocación no interactiva con `--model`, `--permission-mode` y `--respect-workspace-trust false`.
- S3. Materializer de skills y MCP en `.pandorx/materialized/devin` con allowlist.
- S4. Continuidad de sesión con `-r <id>`.
- S5. Capacidades declaradas: LiveOutput, SessionContinuity, CapabilityRecords y WorkspaceReader.
- S6. Catálogo con `ProviderDevin` y los modelos SWE gratuitos, `(Gratis)` solo si $0.
- S7. Registro en `buildProviders` y configuración del binario.
- S8. Rate limit tipado solo si es demostrable; fallo ambiguo sin reintento.
- S9. Windows mediante el árbol de procesos de `cliexec`.
- S10. Documentación y matriz de capacidades.

## Tasks

- [ ] T1: Investigar Devin CLI y mapear la arquitectura existente (S1–S10)
- [x] T2: WU1: adaptador mínimo, registro y config del binario
- [x] T3: WU2: materializer de skills y MCP
- [x] T4: WU3: sesión, salida viva y rate limit demostrable
- [x] T5: WU4: catálogo de modelos gratuitos, documentación y verificación final

## Log

- L1: Plan propuesto tras la investigación de la documentación de Devin CLI y del mapa de adaptadores del repositorio.
- L2: WU1 completada: adaptador `devin` mínimo (S1, S2, S5), constante y registro del proveedor (S7) y pruebas fakebin con `-race` (S9).
- L3: WU2 completada: skills y MCP materializados en `.pandorx/materialized/devin` (0700/0600, allowlist, solo referencias de entorno) y proyectados de forma efímera a `.devin` para que el CLI los cargue (S3).
- L4: WU3 completada: reanudación con `-r <id>` propagando el id propio de la sesión sin inventarlo (S4), salida viva verificada sobre el demuxer existente y rate limit no tipado al no ser demostrable desde `-p` (S8).
- L5: WU4 completada: catálogo `devin/swe-2`, `devin/swe-2-1` y `devin/swe-2-flash` con 262K y "(Gratis)" condicional a la oferta del plan (S6), guía de uso y matriz de capacidades en docs/README (S10), y verificación final criterio → prueba con build, vet, `-race` y `pdd pr-size`.
