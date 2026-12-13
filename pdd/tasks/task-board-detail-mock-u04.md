# Task: Tablero y detalle de tareas con mock (U04)

Slug: task-board-detail-mock-u04
Status: active
Date: 2026-12-13

## Context

Tablero y detalle de tareas con mock (U04)

## Specs

S1. Definir la frontera de Tasks: Extender el shell con una capacidad `tasks/` reconocible. Mantener dominio/casos de uso independientes de React/Wails, declarar los ports junto a su consumidor y tratar React como adaptador de entrada y los datos mock como adaptador de salida. Evitar carpetas globales por framework y boilerplate sin frontera real.
S2. Navegar tablero y detalle: Mostrar tareas ficticias agrupadas por estado y permitir abrir/cerrar el detalle con navegación coherente, semántica accesible y estados vacíos/loading/error representables por el mock.
S3. Crear y editar solo en el mock: Permitir crear/editar datos locales de demostración y representar por separado estado de tarea y acciones de aprobación. No iniciar Jobs, delegaciones, ejecuciones, reanudaciones humanas ni servicios reales.
S4. Verificar comportamiento y límites: Validar TypeScript/Vite con pnpm y hacer una comprobación manual de navegación por teclado, foco, detalle, creación/edición, estados y viewport estrecho. No añadir un test runner en esta unidad si el proyecto sigue sin uno.
S5. Registrar evidencia y tamaño: Documentar evidencia y limitaciones en el PDD; ejecutar diff-check y medir contra develop, manteniendo el objetivo ≤400 y el máximo 600 líneas.

## Tasks

- [x] T1: Inspeccionar el patrón de Overview, shell y tokens actuales
- [x] T2: Añadir el límite Tasks con port y adaptador mock mínimo
- [x] T3: Implementar tablero, detalle y mutaciones locales accesibles
- [x] T4: Ejecutar build y verificaciones manuales, registrar evidencia y diff

## Log

- L1: Task scaffolded for slug "task-board-detail-mock-u04": Tablero y detalle de tareas con mock (U04).
- L2: U04 implementada y validada; evidencia reproducible resumida en `pdd/progress/task-board-detail-mock-u04.md`, sin añadir test runner ni pnpm lockfile.