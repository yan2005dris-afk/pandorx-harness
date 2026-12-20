# ADR 0050: El harness es el núcleo; TUI y Studio son clientes de los mismos contratos

- **Status:** Proposed (para aprobación humana)
- **Date:** 2026-12-20
- **Deciders:** Pandorx project owner
- **Related:** ADR 0003 (Wails), 0008/0010 (Studio), 0032 (frontera SO), 0041 (conversaciones), 0048 (sesiones); A24, A46, A47; issues #62-#64, #80-#81

## Contexto

Studio (Wails) creció como cliente de escritorio y convive con la TUI (bubbletea) y el CLI. El riesgo de cada unidad de UI es que una interfaz gane lógica propia, o que Studio pase a ser "el" producto y la TUI quede atrás. La pregunta del dueño del proyecto es explícita: quiere poder usar tanto la TUI como la app de escritorio.

## Decisión

### D1. Un núcleo, varias interfaces

El harness Go (`internal/...`) es la única fuente de verdad: casos de uso, gobernanza, Jobs, SQLite y el broker IPC. La TUI, el CLI y Studio son clientes que consumen sus contratos; ninguna interfaz implementa reglas de negocio propias.

### D2. La TUI sigue siendo de primera clase

`cmd/pandorx` y `internal/orchestration/adapters/tui` no se retiran ni se degradan cuando avanza Studio. Toda capacidad nueva debe ser alcanzable desde el contrato compartido, no solo desde la UI de escritorio.

### D3. Studio es un cliente más, con su propio módulo

`studio/` vive aparte porque Wails/GTK impone dependencias de build que el harness no debe arrastrar (CI sin webkitgtk). Consume API pública (`pkg/ipc`), IPC (A24) y los DTO de A46; nunca importa `internal/` ni abre SQLite para leer eventos.

### D4. Las mutaciones pasan por el camino gobernado

Responder un checkpoint viaja por el broker, que posee la base y aplica el caso de uso. Cualquier otra mutación (p. ej. decisión de revisión) se diseña en su unidad con el mismo criterio: un solo camino gobernado, sin atajos por UI.

## Consecuencias

- TUI y Studio pueden coexistir y evolucionar por separado.
- Las interfaces nuevas no duplican gobernanza: si falta un contrato, se expone en el núcleo (como `pkg/ipc`).
- Studio puede quedarse como app de escritorio sin convertirse en requisito para usar Pandorx.
- Coste: mantener dos frontends y sus pruebas; el contrato compartido es el que amortiza.

## Alternativas consideradas

1. **Studio como único frontend y retirar la TUI.** Rechazada: la terminal sigue siendo el modo base y el usuario quiere ambas.
2. **Lógica compartida copiada en cada UI.** Rechazada: duplica gobernanza y diverge.
3. **Studio dentro del módulo principal.** Rechazada: mete Wails/GTK/CGO en el build y CI del harness (ver U06 WU2b).
