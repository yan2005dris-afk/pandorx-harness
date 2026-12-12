# Task: [A17] Auditar y limitar delegación anidada

Slug: audit-nested-delegation-a17
Status: active
Date: 2026-12-12

## Context

Auditar y reforzar el límite de delegación anidada sobre develop después de A16. Reconstruir el camino padre-orquestador → Job/worker → propuestas y Jobs hijos, además del native fallback; verificar qué límites ya existen, de dónde proviene la profundidad declarada y si cada entrypoint de creación está realmente protegido. Mantener los agentes hoja: un rol delegado no puede iniciar otra delegación ni reservar otro fallback. Si falta una guarda efectiva, añadirla en el entrypoint antes de abrir la base o reservar recursos. No crear un scheduler, árbol de ejecución, columna de profundidad o coordinador global nuevo. Caracterizar que el padre se pausa/libera su slot antes de despachar hijos y que la admisión existente evita claims por encima de la concurrencia configurada. Sin cerrar issues relacionadas.

## Specs

S1. S1 — Reconstruir las rutas anidadas: Documentar los callers y persistencia de delegate, worker, propuestas/job children y native fallback. Separar Job padre, batch, Jobs hijos, lineage y reservas; citar símbolos y pruebas existentes.
S2. S2 — Verificar límites y confianza de profundidad: Comprobar las guardas de rol delegado en cada comando que crea trabajo, la validación de Depth en native fallback y si Depth es un dato confiable o autodeclarado. Registrar qué ruta evita recursión y cualquier entrypoint que pueda eludirla.
S3. S3 — Hacer cumplir agentes hoja: Preservar el límite aprobado de que un agente delegado no inicia trabajo descendiente. Añadir una prueba de comando para native-fallback begin con rol delegado y Depth=0; si la auditoría confirma que el entrypoint carece de guarda, aplicar requireParentOrchestrator antes de leer/escribir estado. El orquestador raíz autorizado debe conservar el flujo de fallback.
S4. S4 — Verificar progreso sin deadlock: Probar/documentar que el Job padre está pausado en needs_input y libera su slot antes de encolar Jobs hijos; comprobar que la admisión existente limita claims al concurrency configurado. No introducir reservas ni límites globales nuevos.

## Tasks

- [ ] T1: Auditar callers, persistencia y límites de delegación descendiente
- [ ] T2: Añadir la guarda faltante y pruebas del límite de agentes hoja
- [ ] T3: Caracterizar la pausa del padre y la admisión de jobs hijos
- [ ] T4: Registrar evidencia y verificar diff menor a 600 líneas

## Log

- L1: Task scaffolded for slug "audit-nested-delegation-a17": [A17] Auditar y limitar delegación anidada.

- L2: El usuario aprobó el plan y autorizó ejecución mediante Pandorx; revisión automática sigue requiriendo aprobación humana.
