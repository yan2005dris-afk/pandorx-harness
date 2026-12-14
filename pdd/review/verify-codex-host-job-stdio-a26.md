# Plan: Verify Codex host integration for Job STDIO (A26 / #52)

Status: review

## 1. Descripción y alcance

Caracterizar en Codex CLI si el host conserva un proceso MCP STDIO entre llamadas y turnos de una misma sesión, si puede completar una llamada pendiente cuando llega un evento sintético y si una notificación espontánea recibida en reposo inicia un nuevo turno. Documentar un fallback sustentado por la prueba.

La implementación de A25 (`pandorx job stdio`) usa JSON-RPC/NDJSON propio y **no implementa MCP**. Codex conecta procesos STDIO mediante su contrato MCP, por lo que este experimento usará un probe MCP mínimo, aislado y sin integración con la DB ni el código de producción de Pandorx. No convertirá A25 en MCP ni probará hosts distintos de la versión/superficie de Codex que se registre.

Tamaño estimado: S (~100-250 líneas entre probe y documentación).
Estrategia de entrega: Single Pull Request a develop, máximo 600 líneas frente a su base inmediata.

## 2. Dependencias previas

- A25 (#51) integrada por PR #125 y #126.
- Issue #52; la siguiente al resolverla es #53.
- Codex CLI disponible para el experimento. La inspección local observó `codex-cli 0.177.3`; volver a registrar versión al ejecutar.

## 3. Specs numeradas

- **S1 — Persistencia del proceso:** correr una sesión interactiva de Codex con un probe MCP que anote PID, inicio y cierre en un log temporal. Registrar si el PID se conserva durante una llamada pendiente y en turnos consecutivos del mismo hilo. Un proceso nuevo o una sesión reiniciada se considera cambio observable, no un fallo del probe.
- **S2 — Respuesta mientras espera:** invocar `wait_for_probe_event`; el probe mantiene abierta la llamada MCP, recibe el evento sintético mediante una entrada de control temporal y devuelve un resultado. Medir si Codex retoma el turno en la misma sesión/proceso. Diferenciar esto de una notificación espontánea.
- **S3 — Notificación espontánea:** cuando no hay llamada pendiente, el probe envía una notificación servidor→cliente MCP válida, con ID de proceso y nonce sintético. Observar si Codex solo recibe/registra/refresca el evento o también programa otro turno del agente. No deducir “wake-up” a partir de que el proceso siga vivo o de que el cliente acepte la notificación.
- **S4 — Fallback:** si el host no inicia un turno por una notificación inactiva, documentar el fallback medido: llamada MCP pendiente con timeout/cancelación definidos, o polling/seguimiento explícito desde el host. Si la prueba es inconclusa, registrar lo que falta y no declarar capacidad de wake-up.
- **S5 — Aislamiento y reproducibilidad:** el probe usa únicamente valores sintéticos y archivos bajo `t.TempDir` o un directorio temporal. La receta usa configuración de Codex por invocación/aislada; no debe editar `~/.codex/config.toml`, el workspace del usuario ni la base real de Pandorx. Registrar Codex CLI, superficie (TUI local), comandos, salidas observables, tiempos y límites.

El probe debe implementar solo el mínimo de MCP necesario para inicialización, anuncio de herramientas, una llamada bloqueable y el envío controlado de la notificación elegida. stdout queda reservado al protocolo; los registros de PID/eventos van a stderr o al archivo temporal. Sin red, secretos, cambios de DB, cambios de producción ni pruebas con jobs reales.

## 4. Contrato de entrada

- Host real: Codex CLI interactivo y el contrato MCP/STDIO soportado por la versión registrada.
- Probe temporal que implementa MCP mínimo y controla eventos sintéticos.
- Documentación A25, que declara el transporte propio no-MCP.

## 5. Contrato de salida

- `experiments/codex-host-probe/main.go`: probe MCP experimental, sin dependencias de runtime de producción.
- `experiments/codex-host-probe/README.md`: configuración temporal, pasos para reproducir S1-S3, señales a observar y limpieza segura del directorio temporal.
- Este PDD con tabla de evidencia por spec, resultado (`passed`, `failed`, `inconclusive` o `not_run`), comando/superficie y limitaciones.

La conclusión responderá por separado: (a) si el proceso MCP continúa vivo entre interacciones dentro de la sesión Codex probada; (b) si una llamada pendiente puede completarse por un evento; (c) si una notificación en reposo despierta un nuevo turno. No generalizar a Codex Desktop, IDE, Codex Cloud, Agents API ni otros hosts sin pruebas separadas.

## 6. Seguridad y resiliencia

- No modificar configuración global de Codex; no leer ni registrar credenciales.
- El probe solo maneja el protocolo MCP de prueba y mensajes sintéticos; no recibe el protocolo A25 ni se conecta a SQLite.
- Usar temporal aislado y borrado por el propio procedimiento; no ejecutar comandos que borren rutas del usuario.
- stdout contiene solo JSON-RPC/MCP. Logs de diagnóstico separados.
- La respuesta pendiente tiene timeout y salida por EOF/cancelación; no crear goroutines o procesos huérfanos.
- Ninguna conclusión sobre wake-up se basará solo en que la notificación se envió: se exige evidencia de inicio de un turno posterior del agente.

## 7. Archivos afectados

- `experiments/codex-host-probe/main.go`
- `experiments/codex-host-probe/README.md`
- `pdd/progress/verify-codex-host-job-stdio-a26.md`

No modificar `cmd/pandorx`, `internal/`, `~/.codex/config.toml` ni la base de usuario. Si el probe necesita rutas/dependencias fuera de este listado, detenerse y solicitar una revisión del alcance antes de editar.

## 8. Verificación y evidencia

- Validar el probe localmente con una transcripción MCP sintética: initialize, tools/list, llamada pendiente, evento, notificación en reposo, EOF y limpieza. Pruebas sin Codex no cuentan como evidencia del comportamiento del host.
- Ejecutar la receta en Codex CLI TUI; registrar versión, proceso/PID, timestamps, salida del host visible y si inicia una nueva inferencia. Repetir cada caso relevante tres veces para detectar variación.
- Verificar stdout protocol-only, ausencia de secretos/datos reales, cierre de proceso temporal y `git diff --check`.
- Ejecutar `pandorx pdd pr-size --base origin/develop --head HEAD`; máximo absoluto 600 líneas.
- Completar la tabla:

| Spec | Estado | Evidencia observable | Límites |
|---|---|---|---|
| S1 Proceso entre turnos | passed (1 sesión) | Tres llamadas `probe_state`, antes y después de `wait_for_probe_event`, devolvieron PID `32052` y `started_at=2026-12-14T02:08:49.191917623Z`; TUI permaneció abierta. Log JSONL confirma mismo PID. | Una sesión TUI y una ejecución; no generalizar a otras versiones/superficies. |
| S2 Evento a llamada pendiente | passed (1 llamada) | Espera iniciada `02:11:06.069Z`; el archivo con `synthetic-event-1` se escribió ~`02:11:08Z`; misma llamada devolvió el payload a `02:11:08.188Z`, PID `32052`. | Evento sintético; no prueba eventos de Jobs ni cancelación productiva. |
| S3 Notificación con host en reposo | no wake-up observado (1 intento) | `idle_notification_sent` a `02:11:18.693Z`; sin actividad visible ni nuevo turno durante 12 s. Un turno manual posterior sí recibió `probe_state` con PID `32052`. | Única observación, ventana de 12 s, sin señal independiente de recepción del host; no concluye sobre otros hosts/versiones. |
| S4 Fallback | passed (alcance acotado) | La llamada MCP acotada y pendiente recibió el evento y reanudó el turno activo. Recomendación: mantener espera explícita con timeout; diseñar cancelación/polling aparte. | No se probó cancelación ni política de polling productiva. |
| S5 Aislamiento | passed | Valores sintéticos y archivos en `/tmp/pandorx-a26.dHPmHT`, overrides `-c` por invocación; sin cambios a config global, DB o producción. Se requirió ejecutar TUI fuera del sandbox por error de filesystem de solo lectura. | El proceso Codex todavía podía cargar otros servidores MCP configurados; el prompt limitó llamadas a este probe. |

### Registro de ejecución

- Fecha: 2026-12-14 UTC (hora del host de ejecución; `America/Guayaquil` local seguía en 2026-12-13).
- Superficie: Codex CLI interactivo TUI local; banner `OpenAI Codex v0.177.4`. `codex --version` había informado `codex-cli 0.177.3`; se conserva la discrepancia en vez de asumir equivalencia.
- La prueba inicial dentro del sandbox terminó antes de inicializar el probe con `Read-only file system`; el reintento autorizado fuera del sandbox sí completó S1-S3.
- Solo se hizo una sesión/ejecución, no tres repeticiones. Es una caracterización exploratoria y no una garantía estadística.
- Fallback observado: el host completó una llamada pendiente al llegar el evento sintético. No se verificó cancelación, por lo que una integración real debe definir timeout y cancelación explícitos.

## 9. Memoria y procedencia

- `pandorx memory search "A26 Codex host integration STDIO persistent session wake-up"`: no devolvió una decisión aprobada pertinente.
- `pandorx knowledge search "OpenAI Codex persistent conversation notifications MCP stdio session process lifecycle host wakeup"`: devolvió un issue de comunidad no relacionado; no se usó como evidencia técnica.
- Documentación oficial consultada: [Codex MCP configuration and supported transports](https://learn.chatgpt.com/docs/extend/mcp?surface=cli). Indica que Codex CLI/IDE/desktop comparten configuración MCP, admite servidores STDIO locales y documenta el arranque diferido de servidores MCP opcionales; no afirma que una notificación de servidor en reposo inicie un nuevo turno del agente.
- El hecho de que A25 use STDIO no lo hace compatible directamente con el cliente MCP de Codex: A25 implementa un binding JSON-RPC de aplicación distinto. La prueba de host usará un probe MCP y no cambiará esa decisión.
- CLI local observado al preparar el plan: `codex-cli 0.177.3` (`codex --version`). Registrar de nuevo al ejecutar.
