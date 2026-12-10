# Contrato de CLI para agentes

La primera entrega cubre `memory search` y `delegate`. Ambos seleccionan el
proyecto en este orden: `--workspace DIR`, `PANDORX_WORKSPACE`, directorio
actual. La ruta elegida debe existir y ser un directorio. El proceso puede
invocarse desde otro directorio. En memoria, `--db` permite seleccionar
explícitamente la base de datos. La delegación usa la política y la configuración del proyecto
seleccionado. Si se define `PANDORX_DB`, `delegate` guarda el linaje en esa
base incluso cuando se pasa `--workspace`. Sin esa variable usa la base del
proyecto. Dos proyectos con el mismo `PANDORX_DB` comparten el almacén de linajes.

| Operación | Invocación para automatización | Resultado |
|---|---|---|
| Buscar una decisión | `pandorx memory search basalt --source memory --category decision --json --workspace DIR` | JSON con los resultados de la búsqueda. La representación existente del conjunto vacío debe aceptarse como cero resultados. |
| Delegar hasta la revisión humana | `pandorx delegate --role implementer --task TASK --workspace DIR` | Objeto JSON con rol, proveedor, modelo, estado e identificadores de paso y linaje. El estado de aprobación humana es `awaiting_review_approval`. |
| Listar tarjetas PDD | `pandorx pdd list --workspace DIR` | Array con slug, título, etapa y actividad. |
| Leer una tarjeta | `pandorx pdd read SLUG --workspace DIR` | JSON con slug y las secciones disponibles de plan, evidencia y revisión. Admite tarjetas Kanban y directorios legacy. |
| Tomar trabajo por rol | `pandorx pdd next --role implementer --workspace DIR` | Entrega un ticket listo del registro SQLite y persiste el handoff. Si no hay trabajo elegible devuelve `reason`. Requiere autorización de delegación y un proveedor disponible para el rol. |

Para estas invocaciones el cliente lee el JSON de stdout y conserva stderr
para diagnósticos. Debe comprobar el código de salida y el estado del
resultado de delegación. Un error de validación de workspace devuelve un
código distinto de cero sin resultado en stdout. Los modos interactivos
`--events` y `--live` pueden escribir progreso en stdout. La ausencia de
`tokens_in` o `tokens_out` indica que la respuesta no acredita una medición.

## Reproducción

Compilar con `CGO_ENABLED=0 go build -o /tmp/pandorx-baseline ./cmd/pandorx`
y ejecutar `timeout 60 python3 scripts/cli-baseline.py /tmp/pandorx-baseline`.
El script crea un proyecto temporal, una decisión, un ticket y un catálogo con
dos roles mock. Comprueba los resultados normalizados y el punto de aprobación.
Los tiempos CLI incluyen el arranque del proceso. Los tiempos MCP del script
corresponden a peticiones en una sesión ya inicializada. Estos tiempos miden
operaciones de la interfaz, no el consumo de un agente coordinador.

## Memoria, conocimiento y relaciones

Los comandos de escritura y consulta de relaciones reciben un objeto JSON por
stdin o por `--from-json ARCHIVO`. En caso de éxito devuelven un documento JSON.
Las escrituras registran la procedencia del agente y exigen `source_url`.

| Comando | Entrada y alcance |
|---|---|
| `remember-project [--workspace DIR]` | `category`, `title`, `content`, `source_url` y `tags` opcionales. Guarda una decisión o consideración en la base del proyecto elegido. |
| `remember-knowledge` | `query`, `title`, `content`, `source_url`; admite `tags`, `kind` y `version`. Guarda el hallazgo en la base global. |
| `create-relation [--workspace DIR]` | `source`, `type`, `target` y `evidence` opcional. Cada referencia contiene `scope`, `kind` e `id`. Refresca el índice PDD antes de resolver los extremos. |
| `get-related-records [--workspace DIR]` | `reference`, `direction` y `limit`. Por defecto busca en ambas direcciones y devuelve hasta 10 registros; el máximo es 25. |

`search-knowledge QUERY --json` combina la respuesta de la cascada y hasta cinco
coincidencias del índice local. Si falla el índice conserva el resultado de la
cascada. El formato de texto habitual sigue disponible.

`list-roles --workspace DIR` muestra el origen efectivo de cada rol, su modelo
y proveedor. El array `providers` identifica los proveedores disponibles.
`list-skills --workspace DIR` devuelve los identificadores y descripciones
del catálogo combinado. Los comandos `capability ... list` permiten inspeccionar
los registros completos de cada catálogo individual.

## Símbolos y navegación

Los tres comandos devuelven JSON y aceptan `--workspace DIR`. Cuando se omite,
se usa `PANDORX_WORKSPACE` o el directorio actual.

| Comando | Resultado |
|---|---|
| `pandorx code lookup NAME [--kind func]` | Busca en el índice SQLite de símbolos ya existente. Devuelve `results` y `count`. Un proyecto sin índice devuelve cero resultados. |
| `pandorx code outline FILE.go` | Extrae las declaraciones del archivo actual dentro del workspace. Admite `--max-results` y `--max-bytes`; indica recortes con `truncated`. |
| `pandorx code navigate definition FILE --line 3 --column 2` | Consulta el servidor de lenguaje configurado. Las operaciones son `definition`, `references` e `implementation`. Línea y columna empiezan en uno y la columna cuenta puntos de código Unicode. |

Para navegación, leer el campo `status` de la respuesta JSON. Un proveedor
desactivado o ausente se expresa con `disabled` o `server_missing`. Los límites
de navegación y los formatos de localización coinciden con los de MCP.
