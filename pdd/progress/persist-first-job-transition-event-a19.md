# Plan: Verificar evento durable junto a una transición de job (A19)

Status: progress

## 1. Descripción y alcance
Verificar evento durable junto a una transición de job (A19)

Tamaño estimado: M (~100-400 líneas).
Estrategia de entrega: Un PR de pruebas y evidencia PDD a develop, máximo 600 líneas frente a su base inmediata; no añadir producción ni esquema salvo que se demuestre una brecha y se apruebe el alcance actualizado.

## 2. Dependencias previas
- A18 (#44): PR #113 integrado y issue cerrada por el usuario antes de iniciar A19.

## 3. Specs numeradas
- **S1**: Confirmar mecanismo actual y seleccionar una transición — Revalidar en develop la escritura durable existente y elegir una transición ya soportada, preferentemente Complete running→done, que permita verificar estado, evento y payload no sensible sin crear un segundo journal.
- **S2**: Probar rollback ante caída antes del commit — Con SQLite temporal, demostrar que una terminación abrupta antes del commit no deja confirmado solo el estado o solo el evento. Investigar primero un mecanismo determinista de subprocess/failpoint sin seam de producción; si no es viable dentro de los archivos aprobados, detenerse y solicitar ajuste, sin rebajar el criterio a una prueba ordinaria de error.
- **S3**: Probar recuperación tras caída después del commit — Ejecutar la transición por el repositorio público en un proceso auxiliar, terminar el proceso después del commit antes de que el caller procese otra actividad y reabrir la DB temporal; comprobar estado terminal, un único evento correspondiente, cursor y metadatos, sin contenido privado.
- **S4**: Registrar evidencia y límites — Documentar comandos, resultados, semántica exacta de las simulaciones de caída y límites; pasar pruebas dirigidas, diff-check y límite de 600 líneas. No cerrar issues ni afirmar cobertura más amplia que la transición escogida.

## 4. Contrato de entrada
Base develop en a2b1367 tras PR #113; `delegate_job_events.go` y `mutateWithEvent` ya registran transiciones en una transacción SQLite; pruebas actuales de rollback por fallo de append.

## 5. Contrato de salida
Pruebas aisladas que verifican recuperación atómica antes y después del commit para una transición seleccionada, y evidencia PDD; no se introduce una segunda fuente de eventos ni se amplía el ciclo de vida fuera de alcance.

## 6. Seguridad y resiliencia
Usar únicamente bases SQLite, directorios y procesos hijos temporales en t.TempDir. No tocar la base real, jobs de usuario, esquema productivo ni datos persistentes.
- Destructive Testing Plan:
  La terminación forzada de procesos de prueba se limita a subprocesses propios y DB SQLite temporal; usar deadlines y cleanup fiable; descartar el directorio temporal después de verificar recuperación.

## 7. Archivos afectados
- `internal/project/adapters/sqlite/delegate_job_events_test.go`
- `pdd/tasks/persist-first-job-transition-event-a19.md`
- `pdd/progress/persist-first-job-transition-event-a19.md`

## 8. Estado de planificación
- Plan preparado en `plan/a19-durable-transition-event`, desde `develop` actualizado a `a2b1367`.
- Plan aprobado por el usuario y modo Pandorx autorizado; el ticket está en progreso, antes de encolar la implementación.
- A18 (#44) se cerró por autorización expresa después de integrar el PR #113; dependencia satisfecha.
- Política consultada con `pandorx delegation status`: `allowed=true`, ámbito `global`. Perfil efectivo: implementer `antigravity/gemini-3.8-flash-medium`; en A18 la asignación efectiva del CLI usó Junie por `role_assignments`, así que se registrará el proveedor/modelo real que informe el job A19.
- Reviewer automático no autorizado; el resultado deberá quedar para revisión humana.
- La auditoría A18 ya observó que `mutateWithEvent` escribe estado y evento en la misma transacción para numerosas transiciones. Por tanto el plan prioriza demostrar recuperación ante caída para una transición existente; no presupone que falte código de producción.
- Riesgo de diseño por resolver: la prueba de caída antes del commit debe terminar abruptamente un proceso de prueba en un punto determinista sin añadir hooks de producción. Si el enfoque exige ampliar Section 7 o cambiar el criterio, detenerse y pedir aprobación.

## 9. Memoria del proyecto
- Búsqueda: `pandorx memory search "A19 durable job transition event commit crash rollback SQLite"`.
- Recuperados como antecedentes de ejecuciones, no decisiones de arquitectura: `a991acfacfc4c8cc` (A13: identidad de intento separada de lease generation), `2f6c0f7e91e03a23` (A16: preservar atomicidad de eventos en cancelación), `d3e3b5549662ea3b` (A07: contrastar matriz de transiciones con código) y `3570b9297f69c9b3` (A18: auditoría integrada de eventos). Se contrastarán con `develop` y no sustituyen la evidencia actual.
