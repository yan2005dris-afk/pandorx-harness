# Plan: [A17] Auditar y limitar delegación anidada

Status: progress

## 1. Descripción y alcance
Auditar y reforzar el límite de delegación anidada sobre develop después de A16. Reconstruir el camino padre-orquestador → Job/worker → propuestas y Jobs hijos, además del native fallback; verificar qué límites ya existen, de dónde proviene la profundidad declarada y si cada entrypoint de creación está realmente protegido. Mantener los agentes hoja: un rol delegado no puede iniciar otra delegación ni reservar otro fallback. Si falta una guarda efectiva, añadirla en el entrypoint antes de abrir la base o reservar recursos. No crear un scheduler, árbol de ejecución, columna de profundidad o coordinador global nuevo. Caracterizar que el padre se pausa/libera su slot antes de despachar hijos y que la admisión existente evita claims por encima de la concurrencia configurada. Sin cerrar issues relacionadas.

Tamaño estimado: M (~100-400 líneas).
Estrategia de entrega: Single PR a `develop`, máximo 600 líneas contra su base inmediata.

## 2. Dependencias previas
- A09 #35 (cerrada): caracterización de admisión y reserva antes del claim.
- A12 #38 (cerrada): auditoría de Job, Attempt y lineage.
- develop actualizado tras A16 PR #109 y PR #110; HEAD inicial 9ccb5c5.

## 3. Specs numeradas
- **S1**: S1 — Reconstruir las rutas anidadas — Documentar los callers y persistencia de delegate, worker, propuestas/job children y native fallback. Separar Job padre, batch, Jobs hijos, lineage y reservas; citar símbolos y pruebas existentes.
- **S2**: S2 — Verificar límites y confianza de profundidad — Comprobar las guardas de rol delegado en cada comando que crea trabajo, la validación de Depth en native fallback y si Depth es un dato confiable o autodeclarado. Registrar qué ruta evita recursión y cualquier entrypoint que pueda eludirla.
- **S3**: S3 — Hacer cumplir agentes hoja — Preservar el límite aprobado de que un agente delegado no inicia trabajo descendiente. Añadir una prueba de comando para native-fallback begin con rol delegado y Depth=0; si la auditoría confirma que el entrypoint carece de guarda, aplicar requireParentOrchestrator antes de leer/escribir estado. El orquestador raíz autorizado debe conservar el flujo de fallback.
- **S4**: S4 — Verificar progreso sin deadlock — Probar/documentar que el Job padre está pausado en needs_input y libera su slot antes de encolar Jobs hijos; comprobar que la admisión existente limita claims al concurrency configurado. No introducir reservas ni límites globales nuevos.

## 4. Contrato de entrada
Develop en 9ccb5c5 tras A16; política de agentes hoja de la guía del repositorio; comandos job children y native-fallback; SQLite y sesiones host temporales en pruebas.

## 5. Contrato de salida
PDD con mapa de rutas, límites confirmados y evidencia; pruebas dirigidas de rechazo de delegación recursiva y despacho de hijos sin retener el slot del padre; cambio mínimo de guard si el análisis confirma el hueco. Sin cambios de esquema ni política global de concurrencia.

## 6. Seguridad y resiliencia
Las pruebas verifican que los roles delegados no puedan iniciar otro trabajo y que el fallback raíz preserve autorización y evidencia. Rechazo antes de mutar el store; no se confía en profundidad autodeclarada como único control.
- Destructive Testing Plan:
  Usar workspace, SQLite, sesiones y providers efímeros en t.TempDir(); providers bloqueables/fakes; ninguna llamada a proveedores reales ni ejecución contra jobs o datos del usuario. Verificar que una solicitud rechazada no deja reservas ni Jobs.

## 7. Archivos afectados
- `cmd/pandorx/native_fallback_cmd.go`
- `cmd/pandorx/native_fallback_cmd_test.go`
- `cmd/pandorx/delegated_guard_test.go`
- `cmd/pandorx/job_children_test.go`
- `cmd/pandorx/worker_cmd_test.go`
- `pdd/progress/audit-nested-delegation-a17.md`
- `pdd/tasks/audit-nested-delegation-a17.md`

## 8. Evidencia de aprobación y delegación

- Plan aprobado por el usuario para ejecución con Pandorx; reviewer automático no autorizado.
- Base: rama `plan/a17-nested-delegation` desde `develop` en `9ccb5c5`.
- Política efectiva consultada con `pandorx delegation status`: `allowed=true`, ámbito `global`.
- Se confirmó que no había jobs `queued` en la cola del proyecto antes de iniciar el worker.
- La delegación se registrará en esta sección con job, linaje, proveedor/modelo y evidencia al finalizar.
