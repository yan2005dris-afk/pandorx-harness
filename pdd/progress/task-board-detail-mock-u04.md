# Plan: Tablero y detalle de tareas con mock (U04)

Status: progress

## 1. Descripción y alcance
Tablero y detalle de tareas con mock (U04)

Tamaño estimado: M (~100-400 líneas).
Estrategia de entrega: Un PR a develop, objetivo ≤400 líneas y límite absoluto de 600 líneas frente a develop; mantener la capa de tarea encapsulada y no integrar IPC real.

## 2. Dependencias previas
- Issue relacionada: [#60](https://github.com/yan2005dris-afk/pandorx-harness/issues/60).
- U03 (#59) mergeada; decisión de carpetas frontend por capacidades con límites hexagonales aprobada.

## 3. Specs numeradas
- **S1**: Definir la frontera de Tasks — Extender el shell con una capacidad `tasks/` reconocible. Mantener dominio/casos de uso independientes de React/Wails, declarar los ports junto a su consumidor y tratar React como adaptador de entrada y los datos mock como adaptador de salida. Evitar carpetas globales por framework y boilerplate sin frontera real.
- **S2**: Navegar tablero y detalle — Mostrar tareas ficticias agrupadas por estado y permitir abrir/cerrar el detalle con navegación coherente, semántica accesible y estados vacíos/loading/error representables por el mock.
- **S3**: Crear y editar solo en el mock — Permitir crear/editar datos locales de demostración y representar por separado estado de tarea y acciones de aprobación. No iniciar Jobs, delegaciones, ejecuciones, reanudaciones humanas ni servicios reales.
- **S4**: Verificar comportamiento y límites — Validar TypeScript/Vite con pnpm y hacer una comprobación manual de navegación por teclado, foco, detalle, creación/edición, estados y viewport estrecho. No añadir un test runner en esta unidad si el proyecto sigue sin uno.
- **S5**: Registrar evidencia y tamaño — Documentar evidencia y limitaciones en el PDD; ejecutar diff-check y medir contra develop, manteniendo el objetivo ≤400 y el máximo 600 líneas.

## 4. Contrato de entrada
Task mock tipada con identidad, título, descripción resumida, estado, criterios/metadata de detalle y campos editables locales; sin contrato de backend inventado.

## 5. Contrato de salida
Vista de tablero y detalle navegables, con creación/edición local de datos mock y estados/actions de aprobación claramente separados de la ejecución real.

## 6. Seguridad y resiliencia
Solo datos ficticios locales. No conectar Wails IPC, API, SQLite, worker, provider ni ejecución; no simular reanudación o aprobación efectiva.
- Destructive Testing Plan:
  Sin operaciones destructivas ni datos persistentes: reiniciar la aplicación restaura el escenario mock; verificar todo en navegador/preview y no tocar bases de runtime.

## 7. Archivos afectados
- `experiments/studio-wails-poc/frontend/src/app/App.tsx`
- `experiments/studio-wails-poc/frontend/src/app/StudioShell.tsx`
- `experiments/studio-wails-poc/frontend/src/tasks/domain/task.ts`
- `experiments/studio-wails-poc/frontend/src/tasks/ports/task-repository.ts`
- `experiments/studio-wails-poc/frontend/src/tasks/application/task-board.ts`
- `experiments/studio-wails-poc/frontend/src/tasks/adapters/mock/mock-task-repository.ts`
- `experiments/studio-wails-poc/frontend/src/tasks/ui/TaskBoard.tsx`
- `experiments/studio-wails-poc/frontend/src/tasks/ui/TaskDetail.tsx`
- `experiments/studio-wails-poc/frontend/src/tasks/ui/TaskEditor.tsx`
- `experiments/studio-wails-poc/frontend/src/tasks/ui/tasks.css`
- `experiments/studio-wails-poc/frontend/src/shared/ui/` solo si aparece un componente realmente genérico que pueda reutilizarse.
- `pdd/tasks/task-board-detail-mock-u04.md`
- `pdd/progress/task-board-detail-mock-u04.md`

## 8. Verificación y evidencia
| Specs | Requerido | Comando / check | Estado | Salida observada |
|---|---|---|---|---|
| S4 | Sí | `pnpm install --lockfile=false` (cwd `experiments/studio-wails-poc/frontend`) | passed | exit 0; “Already up to date”, pnpm 12.26.0. |
| S4 | Sí | `pnpm run build` (cwd `experiments/studio-wails-poc/frontend`) | passed | exit 0; `tsc` y Vite 8.2.4, 28 módulos transformados; build en 103 ms. |
| S2, S3, S4 | Sí | Firefox WebDriver BiDi + `node --input-type=module` (script inline con acciones de teclado; URL local `http://127.0.0.1:9245/`) | passed | Reportó edición y retorno de foco, validación de campos, creación local, retorno a la tarjeta creada y reinicio sin persistencia. [Captura desktop](file:///tmp/junie-session-261213-023532-w5vk/tasks-board-desktop.png). |
| S2, S4 | Sí | Firefox WebDriver BiDi + `node --input-type=module` (teclas Tab/ArrowDown/Home en el selector de escenarios) | passed | Loading, empty y error anunciados; el selector conserva foco; regreso a sample muestra 4 tareas; sin botón de aprobación. |
| S2, S4 | Sí | Firefox WebDriver BiDi + `node --input-type=module`, viewport `390×844` | passed | exit 0; `innerWidth=390`, `scrollWidth=390`, columnas `324px`, 4 tarjetas. [Captura móvil](file:///tmp/junie-session-261213-023532-w5vk/tasks-board-mobile-final.png). |
| S5 | Sí | `git diff --check` | passed | exit 0; sin salida ni errores de whitespace. |
| S5 | Sí | `pandorx pdd pr-size --base develop --head HEAD` | inconclusive | exit 0, `+0 -0, 0/600`: solo compara commits y no incluye archivos modificados/no rastreados del worktree. |
| S5 | No (objetivo blando) | `git diff --numstat develop` + `wc -l` de los archivos nuevos | failed | Medición del worktree: 525 líneas añadidas y 2 eliminadas (527 total); supera el objetivo de 400 en 127, pero respeta el máximo absoluto de 600. |
| S5 | Sí (máximo absoluto) | `git diff --numstat develop` + `wc -l` de los archivos nuevos | passed | 527 líneas frente a un máximo de 600; `develop` y `HEAD` parten de `64315a48aa78f7e2ea522fc38699862c66c2e4c6`. |
| S4 | Sí | `pnpm test` | not_run | No hay test runner; se omite de acuerdo con S4 y el alcance aprobado. |
| S1 | No | `pandorx memory search "U04 Studio tasks board task detail mock frontend hexagonal Screaming Architecture"` | inconclusive | exit 1; la base de memoria de este worktree no está inicializada (`pandorx.db` no encontrada). |

No se ejecutó CI ni reviewer automático. El build creó `pnpm-lock.yaml` durante la resolución automática de pnpm; se eliminó y no se incluye en el cambio. La primera corrida combinada de BiDi terminó con exit 1 por una suposición de foco del guion al entrar al viewport estrecho; se repitió la comprobación móvil separadamente y pasó. Los resultados de CRUD anteriores a ese fallo fueron exitosos.

| S5 | Sí | pandorx pdd pr-size --base develop --head HEAD (tras el checkpoint) | passed | +528 -2, 530/600 counted lines; rama limpia. | Salida CLI local. | passed |

## 9. Memoria del proyecto
- Revisión manual del orquestador: sin hallazgos bloqueantes en el aislamiento mock, los límites de la capacidad Tasks, el flujo de teclado/foco ni el layout responsive. El diff final es 530/600 líneas; supera en 130 el objetivo recomendado de 400, pero queda bajo el máximo. Las capturas de Firefox están en /tmp y no son artefactos persistentes del PR.
- Seguir la decisión aprobada `Studio frontend: capacidades con límites hexagonales`: capacidades de primer nivel, límites hexagonales pragmáticos, `app/` para composición, `shared/ui/` solo para piezas genéricas y `theme/` para tokens.
- Se intentó `pandorx memory search "U04 Studio tasks board task detail mock frontend hexagonal Screaming Architecture"`; fue inconclusive: no existe `pandorx.db` inicializada para este worktree. Se siguió la decisión aprobada recuperada en el contexto de la tarea y el árbol U03 integrado.
- U04 no modifica ADR 0020 ni introduce contratos de backend; no se registra una nueva decisión arquitectónica por construir una vista con mock.