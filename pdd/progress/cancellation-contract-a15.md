# Plan: [A15] Diseñar contrato de cancelación y estados intermedios

Status: progress

## 1. Descripción y alcance

Auditar las rutas existentes de cancelación de Jobs y entregar un diseño versionado del contrato futuro para la solicitud, parada efectiva del proceso, resultados parciales, autorización y recuperación. Esta tarea se limita a documentación de diseño; no modifica código Go, estados persistidos, comandos, API, esquema, eventos ni tests. Tamaño estimado S (~100–250 líneas de documentación).

El diseño distinguirá al menos **solicitud aceptada** de **proceso detenido**. Propondrá nombres y semántica para estados intermedios/terminales (incluyendo si hace falta `cancelling`/`cancelled`), tratamiento de resultados parciales, autorización/idempotencia y evidencia de que procesos/recursos dejaron de ejecutarse. No asumirá que cancelar un contexto Go revierte una llamada externa, que matar el worker confirma que el hijo se detuvo, ni que un lease vencido representa una cancelación intencional.

Entrega: un PDD de progreso con inventario, tabla de transiciones candidatas, alternativas, invariantes, carreras y preguntas abiertas, todo respaldado por referencias versionadas. Sin implementar decisiones todavía.

Estrategia: Single Pull Request documental a `develop`, máximo 600 líneas.

## 2. Dependencias previas

- A07 #33 — matriz observada de transiciones y eventos; integrada.
- A12 #38 — persistencia y recuperación de Job; integrada.
- A14 #40 — política de recuperación; integrada en PR #107. La política es pura y no se conecta al worker.
- Todas las dependencias GitHub listadas en #41 están cerradas.

## 3. Specs numeradas

- **S1 — Comportamiento actual:** documentar cancelación por contexto recibido en `executeJob`, cancelación ante pérdida de lease, retorno de `workerpool.Serve`, error final persistido, estados/eventos y cleanup. Distinguir lo demostrado por código/tests de lo desconocido para señales del SO y procesos hijos.
- **S2 — Solicitud/confirmación:** proponer transiciones y respuestas que separen request accepted, cancellation in progress, process stopped y no-longer-cancellable. Comparar estados explícitos frente a evento/proyección; definir idempotencia, terminales y cancelación antes/después del claim.
- **S3 — Resultado/permisos:** proponer qué se informa cuando hay output, lineage, steps o worktree parcial; preservar evidencia y no prometer rollback de efectos externos. Definir actores/autorización, alcance individual/grupo y auditoría como contratos futuros.
- **S4 — Carrera/recuperación:** cubrir solicitud contra Complete/Fail/Heartbeat/lease reclamado, stop/timeout del proceso hijo, cleanup y reinicio. Proponer invariantes que impidan al owner cancelado escribir, evitar doble ejecución y hacer recuperables los recursos; señalar qué requiere evidencia/runtime que hoy no existe.

## 4. Contrato de entrada

Issue #41 y criterios inspeccionados. Base de diseño: `origin/develop` en `bfd279c69f744ab777997d0f9e6730e5e5e4dfdb`. Primera inspección encontró `executeJob` basado en `cmd.Context`, `context.WithCancelCause` para pérdida del lease, `Fail` para una cancelación externa que conserve el lease, estados actuales sin `cancelling/cancelled`, y `workerpool.Serve` que detiene polling y espera a los runners cuando termina el contexto.

## 5. Contrato de salida

PDD de progreso exclusivamente documental con: matriz de causas/actores; tabla de estados/transiciones candidatas; contrato de respuesta y resultados parciales; autorización/idempotencia; carreras y recuperación; evidencia existente, límites, alternativas y preguntas que requieren aprobación antes de implementación. Sin cambio de comportamiento ni tests nuevos.

## 6. Seguridad y resiliencia

- Una solicitud aceptada no se reporta como proceso detenido hasta contar con evidencia definida.
- Distinguir cancelación explícita de shutdown del worker, pérdida de lease y caída abrupta.
- Nunca afirmar rollback de efectos externos por cancelar un contexto.
- No dejar que el owner que perdió o canceló su lease escriba sobre el Job; citar el fencing existente.
- No cerrar issues relacionadas. No tocar datos reales; no se requieren pruebas destructivas ni DB.

## 7. Archivos afectados

- `pdd/tasks/cancellation-contract-a15.md` (spec del work item aprobada).
- `pdd/progress/cancellation-contract-a15.md` (documento vivo con auditoría, diseño y evidencia).

No se permiten archivos de producción, API, schema, tests ni nuevos estados en esta tarea.
