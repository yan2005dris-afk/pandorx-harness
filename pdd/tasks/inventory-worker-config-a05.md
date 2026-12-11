# Task: Inventariar precedencia de concurrencia y configuración (A05)

Slug: inventory-worker-config-a05
Status: active
Date: 2026-12-11

## Context

Inventariar precedencia de concurrencia y configuración (A05)

## Specs

S1. Inventariar precedencia de concurrencia del worker: Construir una tabla verificada de --concurrency, PANDORX_WORKER_CONCURRENCY, default 5 y precedencia: auto/ausente toma el techo del entorno; número explícito prevalece y solo se limita al mínimo 1; entorno inválido/no positivo conserva el default. Reutilizar ResolveWorkerConcurrency de A06.
S2. Caracterizar admisión y límites locales: Registrar PANDORX_WORKER_MIN_FREE_MB y default 2048 MiB, validación y conducta del admission gate; distinguir techo de slots, reserva de memoria, --max-queued, --lease y --queue-ttl. Describir el fallback cuando la medición de memoria no está disponible y el alcance por proceso.
S3. Caracterizar autoarranque y escalado por cola: Probar/documentar --once y el WorkerSpawnerExec: PANDORX_NO_AUTOSTART=1, queue vacía, techo aplicado a trabajos encolados, throttle de 10s y cuándo permite iniciar capacidad adicional. No inferir un límite global entre procesos.
S4. Registrar matriz, divergencias y evidencia: Agregar al PDD una matriz de valores efectivos, pruebas existentes/nuevas, resultados, límites por proceso/plataforma y preguntas que pertenecen a A11 (#37); conservar hallazgos con evidencia verificable.

## Tasks

- [ ] T1: Auditar flags, entorno, defaults y tests existentes en develop
- [ ] T2: Completar solo pruebas faltantes de parseo/admisión y precedencia
- [ ] T3: Completar caracterización del spawner sin probar límites multiproceso de A11
- [ ] T4: Registrar matriz efectiva, divergencias y evidencia PDD
- [ ] T5: Ejecutar pruebas dirigidas y medir el diff frente a develop

## Log

- L1: Task scaffolded for slug "inventory-worker-config-a05": Inventariar precedencia de concurrencia y configuración (A05).
