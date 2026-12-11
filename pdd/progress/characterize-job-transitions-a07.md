# Plan: Caracterizar transiciones reales del job (A07)

Status: progress

## 1. Descripción y alcance
Caracterizar transiciones reales del job (A07)

Tamaño estimado: S (~10-50 líneas).
Estrategia de entrega: Un PR documental a develop, con diff máximo de 600 líneas. No modificar código de producción ni reimplementar cobertura ya integrada.

## 2. Dependencias previas
- Issue #27 (A01, cerrada)
- Issue #29 (A03, cerrada)
- Issue #32 (A06, cerrada)
- PR #86 (máquina de estados de jobs)
- PRs #89 y #90 (journal durable de transiciones)
- pdd/review/job-state-machine.md
- pdd/archive/job-transition-event-audit.md

## 3. Specs numeradas
- **S1**: Inventario actual contra develop — Contrastar estados, escritores, operaciones y predicados SQL de jobs con el código actual, la política pura de transiciones y los callers humanos/administrativos. Incluir enqueue, claim y recuperación, complete/fail/skip, pausas, respuesta humana, checkpoint hijo, resolución suspendida, expiración y heartbeat.
- **S2**: Matriz verificable de transiciones — Consolidar una tabla de origen/destino, operación y actor, condición de lease/autorización, carácter terminal, evento durable y pruebas existentes. Diferenciar cambio de estado, renovación de lease y resolución que conserva estado.
- **S3**: Discrepancias, límites y evidencia — Registrar discrepancias reales entre documentación, implementación y pruebas, o declarar que no se encontraron. Citar archivos/tests/comandos ya ejecutados con resultados disponibles; no volver a ejecutar pruebas destructivas sobre datos reales ni afirmar garantías fuera de la evidencia.

## 4. Contrato de entrada
Base develop actualizada en f8ace68 o commit posterior de develop; issue #33 y los PDD integrados de job-state-machine y job-transition-event-audit.

## 5. Contrato de salida
PDD A07 en revisión con matriz actualizada de transiciones y referencias verificables a código y tests. Sin cambios de comportamiento ni cierre automático de issues relacionadas.

## 6. Seguridad y resiliencia
Trabajo de caracterización documental. Mantener contratos y datos existentes; no escribir en bases del usuario, no invocar proveedores reales y no introducir migraciones ni cambios en SQLite.
- Destructive Testing Plan:
  No se requieren pruebas destructivas nuevas. Si una verificación adicional de persistencia o carrera resulta necesaria, usar únicamente SQLite y filesystem efímeros bajo t.TempDir; nunca apuntar al workspace ni a la base real del usuario.

## 7. Archivos afectados
- `pdd/tasks/characterize-job-transitions-a07.md`
- `pdd/plan/characterize-job-transitions-a07.md`
