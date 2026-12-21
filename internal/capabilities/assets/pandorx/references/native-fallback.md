### Fallback nativo de una implementación

Usa el fallback nativo solo cuando el usuario lo autorizó para esa unidad, la
política del workspace lo permite y el CLI confirma
`delegate_provider_unavailable`. Los fallos ambiguos, las denegaciones de
política y los errores durante una ejecución ya iniciada no habilitan un
segundo despacho.

En Codex, confirma que estás en el orquestador raíz y que esta sesión expone
`spawn_agent` y permite esperar su resultado. Si falta alguna capacidad,
comunica el bloqueo. Desde el workspace del encargo, envía a
`pandorx delegation native-fallback begin` un JSON por stdin:

```json
{"unit":"slug/unidad-1","runtime":"codex","capability":"spawn_agent","cause":"delegate_provider_unavailable","depth":0,"authorized":true,"task":"Implementar la unidad 1","acceptance":["Pasa la prueba de regresión"],"references":["pdd/plan/slug.md"]}
```

Si el comando devuelve `reserved`, invoca una vez el subagente implementador del
anfitrión con la tarea, los criterios y las referencias devueltas. Pasa también
la instrucción que lo convierte en un agente hoja y entrega solo el contexto
necesario. Usa el identificador de la misma unidad en todo el flujo y evita
un nuevo despacho MCP para esa unidad una vez reservada la ruta nativa.

Conserva el `id` de la reserva. Al verificar la evidencia del implementador,
envía `id`, `agent_id`, una lista de referencias en `evidence` y el estado
`awaiting_review_approval` a `pandorx delegation native-fallback finish`.
Presenta la evidencia al usuario y espera su decisión de revisión. Si el
subagente falla, registra `failed` y el motivo en la evidencia. Si no puedes
confirmar si arrancó o terminó, registra `indeterminate` y mantén la reserva
hasta saber el resultado. Lista las reservas activas con
`pandorx delegation native-fallback status` y registra una obsoleta, con la
evidencia del motivo, con
`pandorx delegation native-fallback reconcile --id <id> --state indeterminate --evidence "..."`.
Evita valores secretos en los datos del registro.
