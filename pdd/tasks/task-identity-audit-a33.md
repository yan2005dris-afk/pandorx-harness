# Task: [A33.1] Contrastar Task de producto con Task PDD y subtareas

Slug: task-identity-audit-a33
Status: progress
Date: 2026-12-17

## Context

[A33.1] de la épica #67 (Identidad de tareas de producto y PDD, M3). Hoy conviven varias identidades de "tarea" en el repositorio: el `WorkLogEntry` de producto (`internal/project/domain/worklog.go`), la `Task`/`Subtask` del board PDD en SQLite (`internal/pdd/app/board/board.go`), el documento de feature `pdd/tasks/<slug>.md`, el documento vivo `pdd/{plan,progress,review,archive}/<slug>.md`, las referencias del índice de relaciones y las ejecuciones (job, attempt, lineage, step). La unidad compara estas representaciones en identidad, cardinalidad, estados, ejecuciones y consumidores, y decide entre separar y vincular, extender o fusionar.

## Specs

S1. Inventariar los modelos de tarea: Localizar structs, tablas, casos de uso y CLI de cada representación con referencias archivo:línea; incluir WorkLogEntry/BoardTicket, board.Task/Subtask, documentos PDD, referencias de relaciones, WorkItemRef y las ejecuciones job/attempt/lineage.
S2. Contrastar las dimensiones de identidad: Para cada representación registrar clave de identidad, cardinalidad, vocabulario de estados, vínculos con ejecuciones y consumidores; señalar dónde el mismo trabajo recibe claves distintas y dónde dos modelos compiten por el mismo dato.
S3. Registrar lagunas, riesgos y compatibilidad: Documentar vínculos declarados pero no escritos, entradas descartadas por validación, precedencias implícitas y los criterios que cualquier evolución debe preservar sobre tareas existentes (markdown legacy, filas SQLite, payloads JSON, CLI).
S4. Decidir y registrar seguimiento: Comparar separar/vincular, extender y fusionar con la evidencia; recomendar una alternativa sin migración; confirmar o descartar A33.2 y anotar qué necesitan A34, A35, A36 y A46. No implementar.
S5. Definir revisión y autoridad de tarea (A33.2): Decidir clave canónica, autoridad markdown/SQLite, esquema de `Revision:`/`tasks.revision`, semántica de conflicto CAS, alcance de A33.2, CLI, derivación de subtareas, worklog y `pdd/tasks`; registrar el ADR con alternativas, consecuencias y criterios para A34.2/A34.3, A36.1 y A46.1.

## Tasks

- [x] T1: Inventariar structs, tablas, casos de uso y CLI con evidencia
- [x] T2: Contrastar identidad, cardinalidad, estados, ejecuciones y consumidores
- [x] T3: Registrar lagunas, riesgos y criterios de compatibilidad
- [x] T4: Recomendar decisión y unidades siguientes; validar PDD y commit
- [x] T5: Definir revisión y autoridad (A33.2); registrar ADR 0033 y actualizar el plan

## Log

- L1: Task scaffolded for slug "task-identity-audit-a33": [A33.1] Contrastar Task de producto con Task PDD y subtareas.
- L2: Auditoría documental read-only sobre origin/develop 98f4c98; inventariadas seis representaciones de tarea y sus cruces con job/attempt/lineage.
- L3: Recomendación registrada: separar y vincular con clave canónica; A33.2 confirmada y acotada al lado mutable. Sin cambios de producción.
- L4: A33.2 definida en ADR 0033: slug canónico, markdown autoritativo para Status, CAS con expected_revision en markdown y espejo SQLite, subtareas derivadas de ## Tasks. Sin cambios de producción.
