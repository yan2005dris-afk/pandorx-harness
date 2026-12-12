# Task: [A15] Diseñar contrato de cancelación y estados intermedios

Slug: cancellation-contract-a15
Status: active
Date: 2026-12-11

## Context

Issue #41 sigue a A14 (#40), integrada en PR #107. Sus dependencias A07 (#33) y A12 (#38) también están cerradas. El sistema propaga cancelación de contexto y cancela el provider ante pérdida del lease, pero `DelegateJob` no tiene estados `cancelling`/`cancelled` ni una operación de cancelación dirigida a un Job. Antes de implementar esa operación, se necesita acordar qué significa que la solicitud fue aceptada, que el proceso se detuvo, qué evidencia parcial conserva y quién puede pedirla.

## Specs

- **S1 — Inventario actual:** documentar las rutas de cancelación observadas (contexto del worker, pérdida de lease, parada/cierre del proceso), estados/resultados persistidos, eventos, cleanup, worktrees y límites de lo que el provider garantiza.
- **S2 — Contrato de solicitud y estados:** proponer una máquina que distinga solicitud aceptada de proceso detenido; definir estados intermedios/terminales candidatos, idempotencia, cancelación de jobs no iniciados/en curso/terminales y resultados parciales, sin cambiar producción.
- **S3 — Permisos y actores:** identificar quién puede solicitar/confirmar cancelación en CLI/API/grupo y cómo se comprueba ownership/autorización; distinguir cancelación del usuario de pérdida del lease o shutdown del worker.
- **S4 — Recuperación y evidencia:** describir carreras con Complete/Fail/Heartbeat/reclaim, señales de proceso detenido, limpieza recuperable de recursos y límites frente a efectos externos; citar tests existentes y preguntas abiertas. Este work item es de diseño, no añade código ni tests.

## Tasks

- [ ] T1: Seguir rutas existentes de cancelación, pérdida de lease, shutdown y cleanup con referencias a código/tests.
- [ ] T2: Preparar tabla de estados/transiciones y contratos de respuesta, permisos, resultados parciales y recuperación.
- [ ] T3: Comparar alternativas y anotar invariantes y decisiones pendientes antes de cualquier cambio de estado/API.
- [ ] T4: Registrar alcance/límites en el PDD y mantenerlo documental.

## Log

- L1: Issue #41 inspeccionada; #33, #38 y #40 están cerradas.
- L2: La búsqueda de memoria sobre el contrato de cancelación no encontró decisiones previas.
- L3: Rama nueva `feat/cancellation-contract-a15`, basada en `origin/develop` `bfd279c69f744ab777997d0f9e6730e5e5e4dfdb`.
- L4: Plan aprobado por el usuario; modo de ejecución elegido: Pandorx.
