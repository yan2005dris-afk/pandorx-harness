# Review — inventory-runtime-startup-ownership-a31-1

Status: review

## Specs

- S1 ✅ — Entry points y modos CLI quedaron identificados con referencias de source.
- S2 ✅ — El informe distingue ownership del proceso, recursos compartidos en SQLite, recursos hijos y cierres por comando.
- S3 ✅ — Startup/shutdown y límites de cancelación quedan descritos; las garantías de test se diferencian de los tests solo referenciados.
- S4 ✅ — Se recomienda A31.2 para definir un contrato opcional de supervisor/drain; no se implementa ni se impone daemon.

## Verificación observada

- PDD estricto y `pandorx pdd doctor` pasan; `git diff --check` y whitespace de archivos nuevos no reportan problemas.
- Tests y procesos no se ejecutaron porque A31.1 es una auditoría read-only.

## 1. Descripción y alcance
[A31.1] Inventariar arranque, parada y propietarios del runtime

Tamaño estimado: S (~10-50 líneas).
Estrategia de entrega: Un PR documental a develop, con máximo de 600 líneas frente a su base inmediata. Sin cambios de producción ni implementación de un supervisor.

## 2. Dependencias previas
- Épica A31 #65; unidad candidata A31.1. Prerrequisitos indicados: A01 #27 y A05 #31, ambas cerradas. Las dependencias de la épica #36 y #41 también están cerradas.
- Reutilizar y enlazar docs/architecture/runtime-characterization-v1.md (#27); ampliar el inventario de ownership/lifecycle sin duplicar la caracterización de claim y ejecución del worker.

## 3. Specs numeradas
- **S1**: Mapear entrypoints y modos de proceso — Inspeccionar la composición CLI actual y las rutas de arranque de los modos standalone/foreground, worker --once y worker continuo. Registrar procesos padre/hijo y señales/contextos que inician o terminan cada modo; distinguir hechos del código, comportamiento cubierto por tests y arquitectura objetivo.
- **S2**: Inventariar componentes y ownership de recursos — Para los componentes relevantes del runtime (composición/configuración, worker pool, admisión, SQLite, ejecución de providers/procesos hijos, worktrees, broker/IPC y observadores), identificar quién los crea, quién los usa y quién cancela/cierra sus recursos. Marcar ownership por proceso, recursos compartidos mediante SQLite y componentes externos; no proponer un daemon obligatorio.
- **S3**: Documentar secuencias de startup y shutdown — Producir un diagrama simple y una tabla que muestren orden de arranque/parada para CLI standalone y worker. Registrar plazos, waits, cancelaciones y limpieza solo cuando estén demostrados por implementación o tests. Enlazar las pruebas existentes pertinentes sin ejecutar ni añadir pruebas en este ítem documental.
- **S4**: Registrar límites y decisión de seguimiento — Comparar el runtime observado con el alcance A31 sin tratar el Plan Maestro como implementación. Documentar brechas verificadas, incertidumbres y si A31.2 necesita definir un contrato de supervisor/drain; no modificar CLI, procesos, configuración ni comportamiento, y mantener la épica #65 abierta.

## 4. Contrato de entrada
Base origin/develop posterior al merge del PR #147; issue epic A31 #65 y dependencias #27, #31, #36 y #41 cerradas. Runtime characterization v1 disponible.

## 5. Contrato de salida
Informe docs/architecture/runtime-startup-ownership-a31.md con mapa verificable de entrypoints, modos, propietarios, secuencias de inicio/cierre, referencias a archivos/tests y límites; PDD con evidencia. Solo documentación, sin cambios de producción, protocolos, esquema o comportamiento.

## 6. Seguridad y resiliencia
Auditoría read-only del código, documentos y tests existentes. No ejecutar workers/providers, no abrir bases reales, no manipular procesos del usuario ni crear fixtures persistentes. No se requieren pruebas destructivas.
- Destructive Testing Plan:
  No destructive tests. Read-only inspection only; do not access the user's SQLite databases, launch runtime processes, or create persistent resources.

## 7. Archivos afectados
- `docs/architecture/runtime-startup-ownership-a31.md`
- `pdd/tasks/inventory-runtime-startup-ownership-a31-1.md`
- `pdd/progress/inventory-runtime-startup-ownership-a31-1.md`

## 8. Evidencia y decisión

S1/S2: La composición actual es CLI por invocación. `main` registra comandos, pero no compone ni posee un supervisor global. `run`, `delegate`, `worker`, STDIO y broker abren recursos dentro del comando; los sinks se cierran al retornar. `worker --once` drena; `worker` continuo espera la cancelación del contexto y el pool espera sus goroutines.

S2: El worker posee admission/pool y DB en el proceso. Una ejecución posee heartbeat, tempdir y worktree; un proveedor CLI es hijo del adapter y la garantía de cancelación difiere entre Unix y Windows. Background delegate puede iniciar un worker one-shot detached que sobrevive al cliente y que el padre no espera. El broker es explícito y no se inicia como daemon; al cancelar su contexto cierra listener/conexiones y espera handlers.

S3: La evidencia fuente cubre cleanup de DB, pool, trabajos, endpoint broker y límites de procesos; los tests existentes están enlazados en el informe, pero no se ejecutaron por ser una auditoría documental read-only. La búsqueda de señales no encontró `signal.Notify`, `signal.NotifyContext` ni `os.Interrupt` en producción; no se halló puente de SIGINT/SIGTERM en `main`.

S4: Continuar con A31.2 para definir un contrato opcional de supervisor/drain, sin implementarlo aquí. Definir si señales del SO se traducen a cancelación, plazo de drain, tratamiento de hijos/detached workers y orden de cierre de DB/endpoint. No inferir un daemon obligatorio; mantener #65 abierta.

Herramientas de navegación: `pandorx code outline` devolvió los símbolos AST de `main.go`, `worker_cmd.go` y `worker_admission.go`; `pandorx code lookup` no devolvió resultados y `pandorx code navigate references` informó `status: disabled`, así que se amplió con lectura acotada y `rg`. No se ejecutaron workers, providers ni tests.

| Specs | Required | State | Exact command | Exit/result and observed output | Output link |
|---|---:|---|---|---|---|
| S1 | yes | passed | `pandorx code outline cmd/pandorx/main.go --max-results 50` | 0; expuso `main` y `newRootCmd`; composición de comandos en source lines 52-109. | `cmd/pandorx/main.go` |
| S1/S2 | yes | passed | `pandorx code outline cmd/pandorx/worker_cmd.go --max-results 100` | 0; expuso `newWorkerCmd`, `runOnce`, `runContinuously`, `executeJob`, heartbeat y cleanup. | `cmd/pandorx/worker_cmd.go` |
| S1/S2 | yes | passed | `pandorx code outline cmd/pandorx/worker_admission.go --max-results 50` | 0; expuso el gate local y sus funciones. | `cmd/pandorx/worker_admission.go` |
| S1/S4 | yes | inconclusive | `pandorx code lookup newRootCmd`; `pandorx code navigate references cmd/pandorx/main.go --line 59 --column 6` | Lookup: `count: 0`; navigate: `status: disabled`. Se amplió con outline, `rg` y lectura fuente; no bloquea el resultado. | Inline |
| S1-S4 | yes | passed | `rg -n "signal\\.Notify|NotifyContext|os\\.Interrupt|SIGTERM|SetContext\\(" cmd/pandorx internal --glob '*.go'` | 0; solo `SetContext` de watcher en `status_cmd.go`; no señales en el código de producción inspeccionado. | Inline |
| S1-S4 | no | not_run | Tests/runtime | No ejecutados según el alcance read-only. Sus referencias fuente están en `docs/architecture/runtime-startup-ownership-a31.md`. | N/A |

La auditoría distingue hechos de source de cobertura indicada por nombres de tests. No crea requisito de supervisor ni cambia comportamiento.

## 9. Revisión y memoria

## Dictamen

approved

La revisión manual no encontró defectos bloqueantes dentro del alcance A31.1. El informe separa rutas observadas y arquitectura objetivo, cita límites de cancelación por OS y no trata la evidencia de nombres de tests como ejecuciones. No hay cambios de producción ni tests ejecutados.

## Límites de la revisión

- `pandorx code navigate` está deshabilitado y el lookup de símbolos no devolvió resultados; se amplió la inspección con outline AST, `rg` y lectura directa.
- No se verificaron los hallazgos mediante ejecución de tests o procesos, de acuerdo con el alcance aprobado.
- El seguimiento A31.2 permanece dentro de la épica #65 como candidato y necesita PDD propio antes de cualquier cambio de runtime.
