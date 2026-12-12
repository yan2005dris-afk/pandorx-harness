# Task: Verificar evento durable junto a una transición de job (A19)

Slug: persist-first-job-transition-event-a19
Status: active
Date: 2026-12-12

## Context

Verificar evento durable junto a una transición de job (A19)

## Specs

S1. Confirmar mecanismo actual y seleccionar una transición: Revalidar en develop la escritura durable existente y elegir una transición ya soportada, preferentemente Complete running→done, que permita verificar estado, evento y payload no sensible sin crear un segundo journal.
S2. Probar rollback ante caída antes del commit: Con SQLite temporal, demostrar que una terminación abrupta antes del commit no deja confirmado solo el estado o solo el evento. Investigar primero un mecanismo determinista de subprocess/failpoint sin seam de producción; si no es viable dentro de los archivos aprobados, detenerse y solicitar ajuste, sin rebajar el criterio a una prueba ordinaria de error.
S3. Probar recuperación tras caída después del commit: Ejecutar la transición por el repositorio público en un proceso auxiliar, terminar el proceso después del commit antes de que el caller procese otra actividad y reabrir la DB temporal; comprobar estado terminal, un único evento correspondiente, cursor y metadatos, sin contenido privado.
S4. Registrar evidencia y límites: Documentar comandos, resultados, semántica exacta de las simulaciones de caída y límites; pasar pruebas dirigidas, diff-check y límite de 600 líneas. No cerrar issues ni afirmar cobertura más amplia que la transición escogida.

## Tasks

- [x] T1: Verificar la transición y las garantías actuales en develop
- [x] T2: Diseñar una simulación determinista de caída antes del commit
- [x] T3: Añadir prueba de recuperación después del commit
- [x] T4: Registrar evidencia, límites y revisión PDD

## Log

- L1: Task scaffolded for slug "persist-first-job-transition-event-a19": Verificar evento durable junto a una transición de job (A19).
- L2: S1 revalidado contra `develop` en `a2b1367`: `Complete` usa running→done y `mutateWithEvent` ejecuta el UPDATE, el append del evento y el commit en una misma transacción.
- L3: S2/S3 cubiertos con subprocesses y DB temporales; el precommit detiene el hijo dentro de un trigger de prueba, sin seam de producción. No se añadió producción ni esquema.
- L4: Evidencia, límites y checks se registran en `pdd/progress/persist-first-job-transition-event-a19.md`; el resultado queda pendiente de revisión humana.
