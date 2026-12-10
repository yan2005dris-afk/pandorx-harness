# Task: Cancelación por pérdida de lease y efectos externos

Slug: lease-cancellation-effects
Status: active
Date: 2026-12-10

## Context

Completar la evidencia y los controles pendientes de los issues #2 y #3 tras el hardening P0. Los tokens de fencing ya protegen SQLite; falta probar el recorrido hasta los procesos y precisar qué efectos externos pueden evitarse.

## Specs

- S1. Una pérdida de lease o un fallo no recuperable de heartbeat cancela el flujo completo, conserva la causa y no publica un resultado del worker anterior.
- S2. Verificar con procesos locales controlados la cancelación del proveedor y de sus descendientes; implementar terminación acotada por plataforma cuando la prueba detecte fugas.
- S3. El checkpoint gestionado por Pandorx usa el contexto de ejecución y verifica la propiedad antes de iniciarse; registrar cualquier estado parcial recuperable.
- S4. Auditar efectos y operaciones administrativas; documentar límites de garantías y mantener aislados los efectos de un worker antiguo y de uno nuevo cuando sea factible.
- S5. Pruebas deterministas con SQLite y repositorios Git efímeros, proveedores falsos, concurrencia y `-race`; ninguna publicación real.

## Tasks

- [ ] T1: Prueba de integración de heartbeat, cancelación, persistencia y limpieza.
- [x] T2: Auditoría y pruebas de procesos padre e hijos; refuerzo por plataforma si corresponde.
- [ ] T3: Comprobación de propiedad y cancelación del checkpoint; prueba de carrera.
- [ ] T4: Auditar transiciones administrativas y efectos externos, registrar límites y evidencia.
- [ ] T5: Ejecutar gates, actualizar evidencia y revisar #2/#3 antes de decidir su cierre.

## Log

- L1: Plan propuesto tras revisar el hardening existente y los issues #2 y #3.
