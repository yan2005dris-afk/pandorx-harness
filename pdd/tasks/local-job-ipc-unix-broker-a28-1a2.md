# Task: A28.1a.2 — Broker opt-in A25 sobre socket Unix

Slug: local-job-ipc-unix-broker-a28-1a2
Status: active
Date: 2026-12-14

## Context

A28.1a.2 — Broker opt-in A25 sobre socket Unix

## Specs

S1. Broker explícito con despacho A25: Añadir comando/servicio opt-in que atienda conexiones mediante el listener A28.1a.1 y reutilice el dispatcher A25. No iniciar daemon automático ni modificar STDIO, métodos, IDs, eventos, cursores o efectos de jobs/answer. Mantener workspace/DB fijo.
S2. Límites y aislamiento: Limitar conexiones, frames y buffers. Los clientes lentos no bloquean a los demás ni crecen sin límite; cerrar conexión no muta/cancela Jobs y permite que el futuro cliente reanude desde el cursor.
S3. Pruebas de integración Linux/macOS: Probar protocolo A25 a través del broker, cursor/feed, EOF no mutante, frame sobredimensionado, límite de conexiones, aislamiento de lector lento y compatibilidad STDIO en runners nativos Linux y macOS. La matriz ya tiene esos runners, pero la expresión del job `job-stdio` debe incluir los tests de broker y endpoint Unix, además de los tests STDIO existentes.

## Tasks

- [ ] T1: Conectar listener a broker/dispatcher A25 y comando opt-in
- [ ] T2: Añadir límites de conexión, frame y backpressure
- [ ] T3: Probar integración Linux/macOS y compatibilidad STDIO
- [ ] T4: Registrar evidencia y mantener diff ≤600 líneas

## Log

- L1: Task scaffolded for slug "local-job-ipc-unix-broker-a28-1a2": A28.1a.2 — Broker opt-in A25 sobre socket Unix.
