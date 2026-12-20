# Task: [U06] Cliente IPC y reconexión para Studio

Slug: studio-ipc-client-u06
Status: active
Date: 2026-12-20
Issue: [#62](https://github.com/yan2005dris-afk/pandorx-harness/issues/62)
Plan: `pdd/plan/studio-ipc-client-u06.md`

## Context

Studio consume el contrato real de suscripción por IPC (reanudar por cursor, marcar datos obsoletos, sin abrir SQLite) y expone las mutaciones de checkpoint y revisión con los contratos A46. El cliente de suscripción vive en `cmd/pandorx` y no es importable: WU1 lo extrae a `internal/project/adapters/ipc`.

## Specs

S1. El cliente de suscripción y sus tipos viven en un paquete interno; el CLI los importa sin cambiar comportamiento.
S2. El cursor confirmado se persiste y la reconexión reanuda desde él.
S3. Un gap marca los datos como obsoletos; nunca se muestran datos viejos como frescos.
S4. Studio no abre SQLite: solo IPC.
S5. Las mutaciones usan los casos de uso y guardas existentes; el frontend no declara rol ni actor.
S6. Las mutaciones siguen los contratos A46 (command id, versión esperada, errores cerrados, aceptación vs confirmación).
S7. La UI usa puertos; el adaptador real reemplaza al mock y el mock se conserva para tests.
S8. Pruebas y límites registrados (Wails no ejecutable en esta máquina).

## Out of scope

- Terminal PTY (U08a), artefactos/diff (U08b), repo separado de Studio, ejecutar la ventana Wails sin GTK4/WebKitGTK.

## Tasks

- [ ] T1 (WU0): promover el PoC a `studio/`.
- [ ] T2 (WU1): extraer el cliente de suscripción y el cursor store a un paquete interno.
- [ ] T3 (WU2): servicio de suscripción del backend de Studio.
- [ ] T4 (WU3): mutaciones de checkpoint y revisión desde Studio.
- [ ] T5 (WU4): frontend real y pruebas.

## Log

- L1 (2026-12-20): task y plan scaffolded para "studio-ipc-client-u06" desde la issue #62, con las decisiones D1-D3 del usuario (Studio en `studio/` de este repo; U06 con lectura y mutaciones; orden U06→U07→U08 con artefactos antes de terminal).
- L3 (2026-12-20): WU1 en `feat/studio-ipc-u06-wu1`: el cliente de suscripción, los tipos de protocolo compartidos y el cursor store se mueven a `internal/project/adapters/ipc` (`Client`, `CursorStore`, `FileCursorStore`, `RPC*`, `ProtocolParams`, `SubscriptionAccepted`, `MaxFrame`); `cmd/pandorx` los importa con alias locales y conserva el broker y el wiring. Sin cambio de protocolo ni de comportamiento; vet limpio en linux, darwin y windows.
- L4 (2026-12-20): WU2 (parte verificable) en `feat/studio-ipc-u06-wu2`: `ipc.Session` acota la ventana de eventos, expone `connected|stale|closed|idle`, marca obsoleto al perder el stream y persiste el cursor con el cliente extraído; `Client.Observer` informa el ciclo de cada conexión. El binding Wails y el transporte por plataforma quedan pendientes: webkitgtk-6.0 ausente en esta máquina impide compilar el módulo `studio/` (declarado en el plan).
- L5 (2026-12-20): corrección de arquitectura: Go prohíbe que el módulo `studio/` importe `internal/`, así que el paquete IPC se mueve a `pkg/ipc` (primera API pública del repo, opción elegida por el usuario entre pkg público y monolito). El binding Wails `SessionService` (start/snapshot/stop, con estados empujados como `session:state`) queda compilado y probado en `studio/` con webkitgtk-6.0 instalado y npm para el frontend.
- L6 (2026-12-20): WU3a en `feat/studio-ipc-u06-wu3-answer`: el cliente multiplexa respuestas por request id sobre la suscripción viva y `Session.Answer` envía la respuesta del checkpoint por IPC (el broker la aplica con su propio handle; Studio no abre SQLite); `AnswerAccepted` distingue aceptación, incluida la repetida (`already_answered`), y `RPCFailure` conserva el código de aplicación. El binding Wails expone `Answer`. La decisión de revisión (WU3b) sigue pendiente de la elección (a) caso de uso en backend o (c) solo lectura.
- L7 (2026-12-20): unidad IPC de WU4 en `feat/studio-ipc-u06-checkpoint`: `Session.Checkpoint` lee la pregunta por IPC, `AnswerSelections` responde checkpoints multi-select (texto y selecciones mutuamente excluyentes las valida el broker), y el binding Wails expone `Checkpoint`/`AnswerSelections`. Con esto el adaptador real del frontend tiene todo lo que necesita.
- L8 (2026-12-20): WU4 (adaptador) en `feat/studio-ipc-u06-frontend-adapter`: `wails-event-console.ts` implementa el puerto de la consola sobre el binding Wails (snapshot acotado, estado de conexión honesto, pregunta del checkpoint, respuesta simple o multi-select) sin abrir SQLite. La composición en `App.tsx` queda para U07, que añade la selección de Job; no hay runner de tests de frontend en el repo (declarado). El build del frontend con npm pasa.
