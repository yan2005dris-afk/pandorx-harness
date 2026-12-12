# Plan: Auditar eventos de grupo y actividad individual (A18)

Status: progress

## 1. Descripción y alcance
Auditar eventos de grupo y actividad individual (A18)

Tamaño estimado: S (~50-150 líneas).
Estrategia de entrega: Un PR documental a develop, con evidencia verificable y por debajo del límite de 600 líneas.

## 2. Dependencias previas
- A01 (#27) cerrada
- A04 (#30) cerrada
- A17 (#43) cerrada; issue desbloqueada

## 3. Specs numeradas
- **S1**: Inventariar el modelo de eventos — Trazar los tipos, productores, tablas, claves, cursores e índices de eventos de grupo y por job; identificar si logs y snapshots de estado son almacenes o señales separadas.
- **S2**: Auditar atomicidad y ciclo de vida — Seguir las transiciones de job y eventos hasta sus transacciones SQLite; determinar qué transiciones producen evento, cuándo se emite y qué garantías de atomicidad e idempotencia existen.
- **S3**: Auditar consumidores, retención y datos sensibles — Mapear CLI y consumidores del repositorio, semántica de cursores/paginación, alcance por grupo/job, retención o ausencia de ella y campos potencialmente sensibles; contrastar con pruebas existentes.
- **S4**: Recomendar evolución mínima y registrar evidencia — Documentar brechas y una decisión verificable sobre reutilizar o ampliar el mecanismo sin duplicarlo; definir qué debe abordar A19 para persistir un primer evento durable. No cambiar código de producción ni esquema en A18.

## 4. Contrato de entrada
Base develop en bea69f4 tras merge de A17; issues #27, #30 y #43 cerradas; contratos existentes de DelegateJobEvent, DelegateJobGroupEvent y SQLite.

## 5. Contrato de salida
Documento PDD de auditoría con mapa de productores/consumidores, esquema y cursores, garantías de atomicidad, retención y sensibilidad, pruebas consultadas, limitaciones y recomendación para A19; sin cambios de producción ni esquema.

## 6. Seguridad y resiliencia
Auditoría de solo lectura sobre código, esquema y pruebas. Si se requiere reproducir una observación, usar exclusivamente SQLite y datos efímeros en t.TempDir; no acceder a la base real ni a jobs de usuario.
- Destructive Testing Plan:
  No se planean pruebas destructivas. Cualquier reproducción de fallos o integridad usará una base SQLite efímera aislada, con rollback o descarte del directorio temporal.

## 7. Archivos afectados
- `pdd/tasks/audit-group-events-a18.md`
- `pdd/progress/audit-group-events-a18.md`

## 8. Aprobación y ejecución
- Plan preparado en `plan/a18-audit-group-events`, desde `develop` actualizado a `bea69f4`.
- Aprobación humana recibida para este plan y para ejecución mediante delegación Pandorx.
- La revisión automática no está autorizada; el resultado requerirá revisión manual después del implementer.
- Política efectiva consultada con `pandorx delegation status`: `allowed=true`, ámbito `global`.
- Perfil efectivo consultado: implementer `antigravity/gemini-3.8-flash-medium`; reviewer `antigravity/gemini-4-argon-medium`.
- La primera transición a progreso falló porque los documentos nuevos aún no estaban bajo control de Git; se añadieron y `pandorx pdd move` completó la transición. El ticket se importó al tablero SQLite.
- Issues verificadas en GitHub: A01 #27 cerrada, A04 #30 cerrada, A17 #43 cerrada; A18 #44 abierta y desbloqueada.

## 9. Memoria del proyecto
- Búsqueda: `pandorx memory search "group events job events SQLite cursor atomic transition retention sensitive fields A18"`.
- Recuperados: `d992accefa827e4b` (A13 y `delegation_group_events_migration_test.go`), `3b01942112a4153f` (A04, comportamiento de `job wait --group` y cursores) y `d3e3b5549662ea3b` (A07, matriz de transiciones). Son antecedentes de ejecución, no decisiones de arquitectura; se usarán como referencias para localizar evidencia, no como sustituto de verificar `develop`.
