# Planificación inicial de proyectos

El orquestador activa esta fase cuando le pides diseñar un proyecto nuevo o definir un prototipo. Si el alcance es ambiguo, consulta al humano. Los documentos Markdown se escriben en `docs/plan/` dentro de un worktree Git y se presentan para aprobación.

| Documento Markdown | Contenido |
|---|---|
| `README.md` | Índice del diseño, estado de aprobación, decisiones abiertas y secuencia de entrega |
| `alcance.md` | Usuarios, objetivos, flujos de negocio, reglas y criterios de aceptación |
| `arquitectura.md` | Componentes, dependencias, decisiones técnicas y flujo de datos |
| `servicios/<servicio>.md` | Responsabilidad, límites, dependencias y criterios de aceptación de cada servicio |
| `contratos.md` | APIs y eventos, formatos, errores, autenticación, compatibilidad e idempotencia cuando corresponda |
| `datos.md` | Propiedad de los datos, entidades, relaciones, restricciones, índices y estrategia de migración |
| `frontend.md` | Pantallas, navegación, estados, accesibilidad y contratos consumidos por la interfaz |
| `operacion.md` | Entornos, despliegue, observabilidad y recuperación según el alcance |

Para solicitar la fase explícitamente en un job, usa `pandorx delegate --role orchestrator --phase planning --task "<mandato>" --background`. Sigue el job con `pandorx job wait <job-id> --json` y devuelve decisiones con `pandorx job answer <job-id>`.

Al aprobar el diseño, desglosa las tareas PDD y enlaza los contratos y secciones pertinentes. Las tareas de implementación conservan sus propias aprobaciones.
