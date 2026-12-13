# Task: Recuperación y clientes lentos de eventos de Jobs (A23)

Slug: recover-slow-job-event-clients-a23
Status: active
Date: 2026-12-13

## Context

Recuperación y clientes lentos de eventos de Jobs (A23)

## Specs

S1. Caracterizar entrega actual: Trazar productor durable, cursor, notificaciones wake, consumidor status --watch, escritura al cliente y comportamiento durante checkpoints. Separar hechos observados de huecos; la base durable y el cursor son autoridad, no el canal de wake.
S2. Definir recuperación de consumidor lento: Acordar límite de memoria y comportamiento ante salida lenta, desconexión, error de escritura y reconexión. No descartar silenciosamente eventos durables; reanudar desde el último cursor confirmado y preservar orden sin duplicados.
S3. Detectar límites de retención sin inventar una política: Contrastar el requisito de señalizar cursores fuera de retención con la política existente de retención indefinida. Emitir una señal explícita solo si la fuente puede demostrar una brecha; no agregar TTL, pruning ni un segundo journal. Si la aceptación requiere una política nueva de retención, detenerse y pedir ajuste de alcance.
S4. Verificar lentitud, reconexión y checkpoints: Con repositorios y clientes controlados, comprobar uso acotado de memoria, que un cliente bloqueado no pierda eventos, reanudación por cursor tras desconectar, orden, ausencia de duplicados, cancelación y estados terminales. Usar SQLite y datos sintéticos temporales.
S5. Registrar evidencia y límites: Actualizar el PDD con comandos/salidas, referencias de código, resultados, límite de retención, diff-check y tamaño frente a develop.

## Tasks

- [ ] T1: Caracterizar productor, wake, cursor y escritor actuales
- [ ] T2: Cerrar solo los huecos confirmados con una política de backpressure/resume acotada
- [ ] T3: Probar lentitud, pérdida de conexión, reconexión, orden y checkpoints con recursos temporales
- [ ] T4: Registrar evidencia, límites y medición del diff

## Log

- L1: Task scaffolded for slug "recover-slow-job-event-clients-a23": Recuperación y clientes lentos de eventos de Jobs (A23).
