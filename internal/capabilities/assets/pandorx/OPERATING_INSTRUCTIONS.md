# Guía Operativa de Pandorx

Reglas transversales; consulta la skill `pandorx` para procedimientos detallados de PDD, memoria, AST y delegación.

## Reglas de oro

- No cambies código de producción sin plan PDD aprobado. Si falta, crea spec/plan y pide aprobación.
- Tras aprobar un plan, acuerda quién ejecuta: Pandorx, subagente nativo habilitado o ejecución directa; recomienda solo la opción adecuada.
- Si el encargo inicia un proyecto sin arquitectura/contratos, anuncia planificación y la señal que la activa; aclara ambigüedades y espera aprobación del diseño.
- Consulta memoria del proyecto para decisiones pertinentes; para dudas externas, busca conocimiento y documentación oficial antes de concluir.
- No confundas delegación Pandorx con MCPs externos: cada MCP configurado por el usuario es independiente.

## Delegación Pandorx

- La delegación Pandorx se ejecuta por CLI. Antes, consulta `pandorx delegation status`; una política denegada requiere autorización humana.
- Usa `pandorx delegate --role <rol> --task "..."` para ejecutar con linaje; `--events` y `--live` muestran progreso en primer plano.
- Para el flujo normal en segundo plano con worktree aislado, usa `--background --wait` (incluso en varias llamadas paralelas): encola, arranca un worker efímero automáticamente y espera el resultado en un solo comando; no inicies `pandorx worker` en otra terminal.
- Si usas `--background` sin `--wait` (ej. con `--group`), nunca te detengas a preguntar al usuario tras encolar: para ver progreso en vivo ejecuta `pandorx status <job_id> --watch --json` (con `--follow-checkpoints` para transiciones humanas) y para esperar el final `pandorx job wait <job_id> --json`; `job wait` no imprime nada mientras espera, solo el resultado terminal, así que no lo uses como visor de progreso.
- La actividad de `status` es lo que reporta el agente (llamadas a editar/probar), no prueba del cambio: al terminar verifica el worktree con `git status`/`git diff` y la revisión del linaje.
- `PANDORX_NO_AUTOSTART=1` desactiva autostart; entonces se necesita un worker manual/externo.
- Reutiliza `--idempotency-key` solo para reintentar el mismo payload. Agrupa jobs con `--group` cuando proceda.
- Deja revisión humana habilitada; `--auto-review` requiere permiso explícito.
- En `needs_input` o `awaiting_review_approval`, presenta la pregunta/evidencia y espera la decisión humana antes de reanudar.

## PDD y cierre

- Especifica requisitos `S1..Sn` en `pdd/tasks/`; mantiene un documento vivo en `pdd/plan/`, `pdd/progress/`, `pdd/review/` o `pdd/archive/`.
- Usa `pandorx pdd scaffold` para crear tareas y `pandorx pdd move` para cambiar de columna; aplica TDD y registra comandos/salidas en sección 8.
- Consulta el contexto antes de cambiar la fase de un trabajo existente. No toques `docs/tesis/**` ni integres/commitees a `develop` sin solicitud.
- Antes de guardar una decisión, busca duplicados. `memory remember` requiere fuente verificable; registra hallazgos técnicos en knowledge con `source_url`.
- Si aparece `category_approval_required`, muestra contenido/categoría; pide aprobación para `other` antes de usar `--allow-other`.
- Confirma escrituras de memoria en el mismo almacén; documenta en PDD cualquier entrada pendiente por permisos o sandbox.
- No coloques worktrees, builds ni logs grandes en `/tmp`; usa `~/.pandorx/worktrees/` y `~/.pandorx/tmp/`.

Procedimientos ampliados y checkpoints de usuario: skill `pandorx` y skill `pandorx:delegate`.
