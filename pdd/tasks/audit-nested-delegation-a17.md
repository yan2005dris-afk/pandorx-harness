# Task: [A17] Auditar y limitar delegación anidada

Slug: audit-nested-delegation-a17
Status: done
Date: 2026-12-12

## Context

Auditar y reforzar el límite de delegación anidada sobre develop después de A16. Reconstruir el camino padre-orquestador → Job/worker → propuestas y Jobs hijos, además del native fallback; verificar qué límites ya existen, de dónde proviene la profundidad declarada y si cada entrypoint de creación está realmente protegido. Mantener los agentes hoja: un rol delegado no puede iniciar otra delegación ni reservar otro fallback. Si falta una guarda efectiva, añadirla en el entrypoint antes de abrir la base o reservar recursos. No crear un scheduler, árbol de ejecución, columna de profundidad o coordinador global nuevo. Caracterizar que el padre se pausa/libera su slot antes de despachar hijos y que la admisión existente evita claims por encima de la concurrencia configurada. Sin cerrar issues relacionadas.

## Specs

S1. S1 — Reconstruir las rutas anidadas: Documentar los callers y persistencia de delegate, worker, propuestas/job children y native fallback. Separar Job padre, batch, Jobs hijos, lineage y reservas; citar símbolos y pruebas existentes.
S2. S2 — Verificar límites y confianza de profundidad: Comprobar las guardas de rol delegado en cada comando que crea trabajo, la validación de Depth en native fallback y si Depth es un dato confiable o autodeclarado. Registrar qué ruta evita recursión y cualquier entrypoint que pueda eludirla.
S3. S3 — Hacer cumplir agentes hoja: Preservar el límite aprobado de que un agente delegado no inicia trabajo descendiente. Añadir una prueba de comando para native-fallback begin con rol delegado y Depth=0; si la auditoría confirma que el entrypoint carece de guarda, aplicar requireParentOrchestrator antes de leer/escribir estado. El orquestador raíz autorizado debe conservar el flujo de fallback.
S4. S4 — Verificar progreso sin deadlock: Probar/documentar que el Job padre está pausado en needs_input y libera su slot antes de encolar Jobs hijos; comprobar que la admisión existente limita claims al concurrency configurado. No introducir reservas ni límites globales nuevos.

## Tasks

- [x] T1: Auditar callers, persistencia y límites de delegación descendiente
- [x] T2: Añadir la guarda faltante y pruebas del límite de agentes hoja
- [x] T3: Caracterizar la pausa del padre y la admisión de jobs hijos
- [x] T4: Registrar evidencia y verificar diff menor a 600 líneas

## Log

- L1: Task scaffolded for slug "audit-nested-delegation-a17": [A17] Auditar y limitar delegación anidada.

- L2: El usuario aprobó el plan y autorizó ejecución mediante Pandorx; revisión automática sigue requiriendo aprobación humana.

- L3 (2026-12-20): revisión completa en `pdd/review/audit-nested-delegation-a17.md` (S1-S4 con evidencia): rutas anidadas reconstruidas, `Depth` del native fallback es autodeclarado, la guarda real es el rol delegado del entorno, el padre pausado libera su slot y la admisión no excede la concurrencia. Sin hallazgos bloqueantes.
- L4 (2026-12-20): la guarda de `native-fallback begin` antes de abrir SQLite y sus pruebas se mergearon en develop como #112 (`bea69f4`). Re-verificado en develop: `TestNativeFallbackBeginRejectsDelegatedAgentBeforeOpeningDatabase`, `TestDelegatedRolesCannotCreateWork`, `TestJobChildrenApprovalReleasesParentSlotAndReusesBatch` y `TestWorkerRunOnceAdmissionConcurrency` pasan. El plan de registro quedó en `pdd/progress/audit-nested-delegation-a17.md`.
