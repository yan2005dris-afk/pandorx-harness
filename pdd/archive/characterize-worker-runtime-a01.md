# Plan: Caracterizar el runtime de workers para A01

Status: done
Issue: [#27](https://github.com/yan2005dris-afk/pandorx-harness/issues/27)
Base: `origin/develop` en `04b72a0c2be534887e0f991878d60c7d77e4ec15`
Siguiente al resolver: [#28](https://github.com/yan2005dris-afk/pandorx-harness/issues/28), además de las issues dependientes enumeradas en #27.

## 1. Descripción y alcance

Caracterizar el runtime de workers existente antes de refactorizarlo. La entrega principal será un inventario versionado, `docs/architecture/runtime-characterization-v1.md`, que conecte entrypoints, consumidores, estados, persistencia, checkpoints y pruebas para worker, claim, heartbeat, native overflow y caminos CLI/MCP.

El inventario distinguirá comportamiento observado en `develop` de arquitectura objetivo. Contrastará cada responsabilidad relevante con `../docs/pandorx-plan-maestro.md` (Pandorx Plan Maestro v3.0) y registrará diferencias, componentes existentes reutilizables y preguntas que la evidencia del repositorio no permita resolver. El documento será una línea base, no una decisión para crear nuevos paquetes o reescribir los actuales.

La caracterización incluirá una ejecución reproducible sin proveedor externo, basada en la prueba existente `TestExecuteJobSuccessfulFlowPublishesCompletion`, que usa dependencias de prueba y recursos temporales. Se documentarán el comando exacto, el estado observado y los límites de esa prueba. No se añadirá ni modificará código de producción, pruebas, contratos, datos ni configuración. Tampoco se cerrarán issues automáticamente.

Tamaño estimado: S (documentación únicamente; objetivo menor a 300 líneas).
Estrategia: un PR de documentación a `develop`, con base inmediata actualizada y un máximo de 600 líneas de diff.

## 2. Dependencias previas

- La issue #27 no tiene prerequisito. Es el inicio de la cadena y bloquea explícitamente #28.
- Base de trabajo: `origin/develop` en `04b72a0c2be534887e0f991878d60c7d77e4ec15`; actualizar y registrar el SHA al comenzar la implementación.
- Plan Maestro v3.0: `../docs/pandorx-plan-maestro.md`. Se consultó su sección de línea base observada, arquitectura objetivo, workers/scheduling/lifecycle y eventos/IPC.
- La política del proyecto indica que #28 debe seguir a esta caracterización. El hecho de que el cambio de expiración de queued esté integrado en PR #85 no demuestra por sí solo que se cumpla el criterio de desbloqueo de #27.
- El PDD y el inventario se limitan a documentación. Cualquier hallazgo que proponga cambiar comportamiento se registra como diferencia o trabajo futuro; su implementación requiere un PDD y aprobación separados.

## 3. Specs numeradas

- **S1 — Grafo de responsabilidades:** documentar los entrypoints y la ruta de llamadas de `pandorx worker`, `pandorx delegate` y el adaptador MCP activo o retirado que resulte de la inspección. Para cada uno registrar archivo/símbolo, entrada, caso de uso invocado, almacenamiento/proceso externo y consumidores. Separar CLI, MCP y otras interfaces; no inferir que existen rutas activas solo porque las menciona un comentario histórico.
- **S2 — Worker y ciclo de Job:** inventariar claim y recuperación, identidad del worker, lease y `lease_generation`, heartbeat, cancelación ante pérdida/error, finalización/fallo y políticas de estado relevantes. Referenciar los escritores, predicados y pruebas existentes; distinguir garantías verificadas por el código de propiedades no cubiertas.
- **S3 — Checkpoint y filesystem:** mapear preparación/limpieza del worktree, verificación del lease, checkpoint Git y comportamiento ante cancelación, pérdida del lease o timeout. Referenciar las pruebas que usan repositorios temporales y especificar qué efectos externos quedan fuera de esa cobertura.
- **S4 — Native overflow:** documentar los puntos donde se calcula saturación y se ofrece o ejecuta fallback nativo, las políticas/autorizaciones que condicionan el flujo, los resultados y pruebas existentes. Distinguir el fallback del worker normal y no proponer cambios de concurrencia.
- **S5 — Estados y persistencia:** incluir un mapa acotado de estados/transiciones que participan en el recorrido caracterizado, las tablas/repositorios responsables y la evidencia de eventos durable disponible. No duplicar el catálogo completo de estados si no afecta estas rutas.
- **S6 — Prueba reproducible sin proveedor:** documentar el comando `go test ./cmd/pandorx -run '^TestExecuteJobSuccessfulFlowPublishesCompletion$' -count=1`, las fixtures temporales/falsas que usa, el resultado esperado y la afirmación limitada que demuestra. No invocar proveedores reales ni acceder a la base del usuario.
- **S7 — Comparación y límites:** contrastar línea base, componentes y contratos actuales con las responsabilidades del Plan Maestro v3.0 (supervisor, scheduler/admission, pool/runner/router, lease/recovery, CLI/MCP/IPC y eventos). Marcar cada punto como presente, parcial, no encontrado o no verificable, con referencias de archivo/símbolo y explicación. Registrar preguntas abiertas sin convertir propuestas arquitectónicas en decisiones.

## 4. Contrato de entrada

- Base examinada: árbol de trabajo limpio basado en el `origin/develop` vigente al iniciar la ejecución; la documentación citará su SHA completo.
- Evidencia permitida: código y pruebas versionados, definiciones de estado/esquema, CLI help cuando sea necesario y el Plan Maestro v3.0 bajo `../docs/`.
- La ejecución reproducible usará exclusivamente fixtures de test, SQLite temporal, directorios temporales y proveedores simulados. No depende de API keys, red, daemon ni proveedor externo.
- Un entrypoint solo se considera activo si se confirma su composición/registro actual. Un comentario que mencione MCP no prueba que haya un servidor MCP activo.

## 5. Contrato de salida

- `docs/architecture/runtime-characterization-v1.md` contiene inventario navegable con rutas y símbolos precisos, flujos, estados relevantes, consumidores, pruebas y comparación con el Plan Maestro.
- Cada afirmación arquitectónica se marca como observada en código, demostrada por prueba, objetivo del Plan Maestro o no verificada.
- El comando reproducible tiene un resultado esperado concreto y una descripción de lo que no demuestra.
- El documento no prescribe cambios funcionales ni altera contratos. Hallazgos que excedan #27 quedan como brechas/preguntas para triage; no se crean issues ni se cierran las existentes desde este plan.
- #28 se considera desbloqueada solo cuando el inventario y la evidencia exigidos por #27 estén completos y revisados. La issue permanece abierta hasta decisión humana.

## 6. Seguridad y resiliencia

- No ejecutar worker contra la base real del proyecto ni iniciar delegaciones/provider calls.
- La prueba usa recursos temporales y dobles de test; confirmar en el código del fixture que no puede resolver credenciales reales antes de ejecutarla.
- No inspeccionar ni registrar prompts, respuestas, secretos, variables sensibles ni contenido privado de bases de datos. El inventario describe tipos de datos y contratos, no valores reales.
- No cambiar archivos ajenos al work item. Preservar `AGENTS.md` sin seguimiento que pertenece al usuario.
- Si la prueba elegida no puede ejecutarse sin proveedor externo al inspeccionar su fixture, detenerse y elegir otra prueba existente con aislamiento demostrable; documentar la decisión antes de ejecutarla.

## 7. Archivos afectados

- Nuevo: `docs/architecture/runtime-characterization-v1.md`.
- Actualizar: `pdd/tasks/characterize-worker-runtime-a01.md` y este plan con evidencia, revisión y procedencia durante el ciclo.
- Sin cambios en código Go, pruebas, esquema, fixtures, configuración o `../docs/pandorx-plan-maestro.md`.

## 8. Verificación y evidencia

- **S1–S7 — caracterización versionada (requerido: sí; estado: passed).** `docs/architecture/runtime-characterization-v1.md` registra entrypoints, consumidores, lifecycle, estados, fencing, heartbeat, checkpoint, native overflow, MCP, mapa de pruebas, contraste con el Plan Maestro v3.0 y límites. Base citada: `04b72a0c2be534887e0f991878d60c7d77e4ec15`.
- **S6 — fixture sin proveedor (requerido: sí; estado: passed).** `go test ./cmd/pandorx -run '^TestExecuteJobSuccessfulFlowPublishesCompletion$' -count=1`; salida `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 0.047s`; versión `go1.27.4-X:nodwarf5 linux/amd64`. Fixture revisado en `cmd/pandorx/worker_lease_integration_test.go:newWorkerLeaseFixture`: SQLite y workspace bajo `t.TempDir`, provider `mock.New()`.
- **S1 — superficie MCP (requerido: sí; estado: passed por inspección).** `cmd/pandorx/main.go:newRootCmd` registra CLI sin comando `mcp`; `TestPandorxDoesNotShipAnMCPCommand` documenta ese contrato y `delegation_architecture_test.go` protege el adaptador retirado. Esta prueba no se ejecutó en esta tarea. Los comentarios históricos de `delegate_cmd.go` no se toman como evidencia de un servidor MCP activo.
- **S1–S7 — referencias y coherencia (requerido: sí; estado: passed por inspección).** Se verificaron en el SHA base los símbolos y pruebas enlazados por el inventario. Las herramientas AST `lookup_symbol`, `code_outline` y `navigate_code` no están disponibles en esta sesión; se usó `rg` para localizar declaraciones y referencias.
- **Validación PDD (requerido: sí; estado: passed).** `pandorx pdd validate plan pdd/progress/characterize-worker-runtime-a01.md`; salida: `Plan ... satisfies canonical PDD structure (7 sections present and ordered)`.
- **Diff check (requerido: sí; estado: passed).** `git diff --cached --check`; código 0, sin salida. Solo están indexados los tres archivos de este work item; el `AGENTS.md` sin seguimiento se preservó.
- **Tamaño del PR (requerido: sí; estado: passed).** `pandorx pdd pr-size --base origin/develop --head HEAD`; salida `+229 -0, 229/600 lines`, merge-base `04b72a0c2be534887e0f991878d60c7d77e4ec15`.
- **CI y merge (requerido: sí; estado: passed).** PR [#93](https://github.com/yan2005dris-afk/pandorx-harness/pull/93), head `88a755d2382267eb553eb82a4e58b08e4461745d`, se integró en `develop` mediante `e0144cb3bfb2f6620f10ca4ad5d99897c5114451`. Runs `48708884717` (límite de 600 líneas) y `48708884792` (CI) concluyeron `success`.
- **Riesgo y reversión:** solo agrega documentación y evidencia; no modifica comportamiento ni datos de ejecución. Revertir el PR elimina el inventario y el PDD de seguimiento.

## 9. Memoria y procedencia

- Búsqueda ejecutada desde la raíz: `pandorx memory search "worker claim heartbeat checkpoint native overflow runtime characterization"`.
- Resultado: 5 coincidencias. Aporta como contexto aprobado el gotcha JOB-01 sobre escrituras sin fencing en todos los métodos; las demás coincidencias tratan decisiones y trabajos de organización previos y no fijan una arquitectura distinta para esta caracterización. No se toman propuestas como decisiones.
- Memoria registrada después de integrar: ID `a01-runtime-characterization-merged-in-pr-93`, categoría `history`, estado `approved`, procedencia `agent`, `source_url=https://github.com/yan2005dris-afk/pandorx-harness/pull/93`.
- Verificación de lectura: `pandorx memory search "A01 characterization e0144cb3 PR 93 mock provider"`; resultado incluye el ID anterior y el resumen de A01 integrado.
- Fuente de arquitectura objetivo: `../docs/pandorx-plan-maestro.md`, título `Pandorx — Plan maestro v3.0`; en particular, línea base observada, límites arquitectónicos y secciones de workers/lifecycle, eventos/IPC e integración con agentes.
- Fuente de alcance y aceptación: issue [#27](https://github.com/yan2005dris-afk/pandorx-harness/issues/27), abierta, sin dependencias; #28 figura como siguiente explícita.
- La memoria recuperada no sustituye la inspección de la base. El recuerdo de cierre registra hechos verificados y límites del alcance, no convierte la arquitectura objetivo del Plan Maestro en decisiones implementadas.
